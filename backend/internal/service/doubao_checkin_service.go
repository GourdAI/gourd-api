package service

// doubao_checkin_service.go 豆包工作每日签到周期任务。
//
// 与 workbuddy/qoder/trae 同构：hours 里每个整点开一个错峰窗口，窗口内逐号推进；
// 当日已成功的号直接跳过（快照短路），账号之间取随机间隔，21 点窗口作失败兜底。
// 上游签到自带幂等（idempotent:true），故多实例重复执行不会重复发额度。
//
// 触发时刻按服务端本地时区（config.timezone 已在启动时落到 time.Local）整点判定；
// 手动签到与定时任务对同一账号并发时由 DoubaoCreditsService 的 singleflight 合并。

import (
	"context"
	"log/slog"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/domain"
)

const doubaoCheckinBatchTimeoutFloor = time.Hour

var doubaoDefaultCheckinHours = []int{9, 21}

// DoubaoCheckinService 驱动豆包账号的每日批量签到。
type DoubaoCheckinService struct {
	credits     *DoubaoCreditsService
	accountRepo AccountRepository
	cfg         *config.Config
	stopCh      chan struct{}
	stopOnce    sync.Once
	wg          sync.WaitGroup
}

// NewDoubaoCheckinService 构造每日签到任务。
func NewDoubaoCheckinService(
	credits *DoubaoCreditsService,
	accountRepo AccountRepository,
	cfg *config.Config,
) *DoubaoCheckinService {
	return &DoubaoCheckinService{
		credits:     credits,
		accountRepo: accountRepo,
		cfg:         cfg,
		stopCh:      make(chan struct{}),
	}
}

// doubaoCheckinHours 解析并归一签到小时列表：配置缺省/空用默认值；越界值丢弃；
// 去重后为空（全部非法）返回 nil（视为关闭）。
func doubaoCheckinHours(cfg *config.Config) []int {
	hours := doubaoDefaultCheckinHours
	if cfg != nil && len(cfg.Gateway.Doubao.CheckinHours) > 0 {
		hours = cfg.Gateway.Doubao.CheckinHours
	}
	seen := make(map[int]struct{}, len(hours))
	out := make([]int, 0, len(hours))
	for _, h := range hours {
		if h < 0 || h > 23 {
			continue
		}
		if _, ok := seen[h]; ok {
			continue
		}
		seen[h] = struct{}{}
		out = append(out, h)
	}
	if len(out) == 0 {
		return nil
	}
	sort.Ints(out)
	return out
}

// Start 启动签到循环；显式关闭（checkin_enabled=false）或小时列表全非法时不启动。
func (s *DoubaoCheckinService) Start() {
	if s == nil || s.credits == nil || s.accountRepo == nil || s.stopCh == nil {
		return
	}
	if s.cfg != nil && !s.cfg.Gateway.Doubao.CheckinEnabled {
		return
	}
	hours := doubaoCheckinHours(s.cfg)
	if len(hours) == 0 {
		return
	}
	settings := doubaoSpreadSettingsFrom(s.cfg)
	slog.Info("doubao checkin service started",
		"hours", hours,
		"spread_window", s.effectiveWindow().String(),
		"account_gap_min", settings.GapMin.String(),
		"account_gap_max", settings.GapMax.String())
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		s.loop(hours)
	}()
}

// Stop 停止签到循环（幂等；等待当前批次收尾）。
func (s *DoubaoCheckinService) Stop() {
	if s == nil || s.stopCh == nil {
		return
	}
	s.stopOnce.Do(func() { close(s.stopCh) })
	s.wg.Wait()
}

func (s *DoubaoCheckinService) effectiveWindow() time.Duration {
	return spreadEffectiveWindow(doubaoSpreadSettingsFrom(s.cfg).Window, doubaoCheckinHours(s.cfg))
}

func (s *DoubaoCheckinService) loop(hours []int) {
	window := spreadEffectiveWindow(doubaoSpreadSettingsFrom(s.cfg).Window, hours)
	spreadTriggerLoop(s.stopCh, hours, window, "doubao-checkin", s.runOnce)
}

// runOnce 开启一个执行窗口，在窗口内逐号推进签到。
func (s *DoubaoCheckinService) runOnce() {
	settings := doubaoSpreadSettingsFrom(s.cfg)
	window := s.effectiveWindow()
	ctx, cancel := context.WithTimeout(context.Background(), window+doubaoCheckinBatchTimeoutFloor)
	defer cancel()

	accounts, err := s.accountRepo.ListByPlatform(ctx, domain.PlatformDoubao)
	if err != nil {
		slog.Warn("doubao checkin list accounts failed", "error", err)
		return
	}
	candidates := make([]*Account, 0, len(accounts))
	for i := range accounts {
		account := &accounts[i]
		if account.Platform != domain.PlatformDoubao || !account.IsActive() {
			continue
		}
		if strings.TrimSpace(account.GetDoubaoCookie()) == "" {
			continue
		}
		candidates = append(candidates, account)
	}

	runner := spreadRunner{
		label:  "checkin",
		window: window,
		gapMin: settings.GapMin,
		gapMax: settings.GapMax,
	}
	stats := runner.run(ctx, s.stopCh, candidates, doubaoCheckinAlreadyDoneToday,
		func(runCtx context.Context, account *Account) spreadRunOutcome {
			result := s.credits.CheckinForAccount(runCtx, account)
			if result == nil {
				return spreadRunFail
			}
			switch result.Status {
			case DoubaoCheckinStatusOK:
				slog.Info("doubao daily check-in claimed",
					"account_id", account.ID, "claimed", result.ClaimedAmount)
				return spreadRunOK
			case DoubaoCheckinStatusAlready:
				return spreadRunOK
			case DoubaoCheckinStatusSkipped:
				slog.Debug("doubao checkin skipped", "account_id", account.ID, "detail", result.Detail)
				return spreadRunSkipped
			default:
				slog.Warn("doubao checkin failed",
					"account_id", account.ID, "status", result.Status, "detail", result.Detail)
				return spreadRunFail
			}
		})

	if stats.Attempted > 0 || stats.Already > 0 || stats.Remaining > 0 {
		slog.Info("doubao checkin window done",
			"task", runner.label,
			"total", len(accounts),
			"candidates", stats.Candidates,
			"already_done", stats.Already,
			"attempted", stats.Attempted,
			"ok", stats.OK,
			"fail", stats.Fail,
			"skipped", stats.Skipped,
			"remaining", stats.Remaining)
	}
}
