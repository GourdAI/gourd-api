package service

// deveco_token.go DevEco accessToken 换票与回写。
//
// DevEco 的 accessToken 是 30 分钟短票；长期票 jwtToken 可随时经
// GET {base}/authrouter/auth/api/jwToken/check（header: refresh=true + jwtToken）
// 换到新票（响应 {status, userInfo:{accessToken, refreshToken, realName, nationalCode}}）。
// 换到的新票立即回写账号凭据（accessToken / refreshToken / expires_at），
// 对齐 trae/qoder 的 token 自愈语义。
//
// 并发纪律：同一账号的在途刷新经 singleflight 合并；刷新失败 30s 冷却，
// 冷却期内不再打上游（凭据仍可用旧票时照常出站）。

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

// devecoRefreshCooldown 刷新失败后的冷却窗口（对齐客户端 REFRESH_COOLDOWN_MS=30s）。
const devecoRefreshCooldown = 30 * time.Second

// devecoTokenCacheTTL 换票结果缓存 TTL。jwToken/check 对同一 jwtToken 重复调用
// 会轮换 accessToken（旧票可能即刻失效），因此绝不能每个请求/调度器 tick 都
// 真打一次换票——同一账号的换票结果在该窗口内直接复用。
const devecoTokenCacheTTL = 15 * time.Minute

// devecoTokenCacheEntry 账号级换票结果缓存项。
type devecoTokenCacheEntry struct {
	accessToken  string
	refreshToken string
	expiresAtMs  int64
	cachedAt     time.Time
}

// devecoTokenRefresher DevEco 换票器（OpenAIGatewayService / AccountTestService 共享）。
// 零值即可用（内部懒初始化锁与状态）。
type devecoTokenRefresher struct {
	mu         sync.Mutex
	cooledDown map[int64]time.Time
	cache      map[int64]devecoTokenCacheEntry
	// inflight 按账号串行化真正的换票（发请求 + 回写 + 落库），避免并发 401
	// 时对同一账号重复换票、最后写入者胜出导致其它请求本地仍持旧票。
	inflight sync.Map // map[int64]*sync.Mutex
}

// accountLock 返回该账号的专属串行锁。
func (r *devecoTokenRefresher) accountLock(accountID int64) *sync.Mutex {
	v, _ := r.inflight.LoadOrStore(accountID, &sync.Mutex{})
	return v.(*sync.Mutex)
}

// cached 返回账号当前可复用的换票结果（存在且未过 TTL）。
func (r *devecoTokenRefresher) cached(accountID int64, now time.Time) (devecoTokenCacheEntry, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	entry, ok := r.cache[accountID]
	if !ok || now.After(entry.cachedAt.Add(devecoTokenCacheTTL)) {
		return devecoTokenCacheEntry{}, false
	}
	return entry, true
}

// storeCache 记录一次成功的换票结果（供 TTL 内复用，避免重复轮换 accessToken）。
func (r *devecoTokenRefresher) storeCache(accountID int64, entry devecoTokenCacheEntry) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.cache == nil {
		r.cache = map[int64]devecoTokenCacheEntry{}
	}
	r.cache[accountID] = entry
}

// invalidateCache 作废账号缓存（force 刷新失败回退旧票时）。
func (r *devecoTokenRefresher) invalidateCache(accountID int64) {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.cache, accountID)
}

var sharedDevEcoTokenRefresher = &devecoTokenRefresher{}

// ensureDevEcoAccessToken 保证 creds.AccessToken 可用：
//   - 有效（存在且未临期）→ 直接返回 nil；
//   - 缺失/临期且 force=false → 尝试换票；无 jwtToken 时返回错误；
//   - force=true（401 自愈）→ 无视有效期直接换票。
//
// 换票成功后回写账号凭据并更新 creds。刷新失败时保留旧票语义由调用方决定
// （转发路径：旧票仍在就继续出站；测试路径：无票即报错）。
func (s *OpenAIGatewayService) ensureDevEcoAccessToken(account *Account, creds *DevEcoCredentials, force bool) error {
	if s == nil || account == nil || creds == nil {
		return fmt.Errorf("deveco refresher unavailable")
	}
	now := time.Now()
	if !force && creds.DevEcoAccessTokenValid(now) {
		return nil
	}
	return sharedDevEcoTokenRefresher.refreshAndApply(account, s.accountRepo, s.httpUpstream, now, creds)
}

// ensureDevEcoAccessTokenForTest 测试路径的换票：与 ensureDevEcoAccessToken 同语义，
// 但走 AccountTestService 自己的依赖。
func (s *AccountTestService) ensureDevEcoAccessTokenForTest(ctx context.Context, account *Account, creds *DevEcoCredentials) error {
	if s == nil || account == nil || creds == nil {
		return fmt.Errorf("deveco refresher unavailable")
	}
	now := time.Now()
	if creds.DevEcoAccessTokenValid(now) {
		return nil
	}
	return sharedDevEcoTokenRefresher.refreshAndApply(account, s.accountRepo, s.httpUpstream, now, creds)
}

// forceDevEcoTokenRefreshForTest 测试路径的强刷（401 自愈）。
func (s *AccountTestService) forceDevEcoTokenRefreshForTest(ctx context.Context, account *Account, creds *DevEcoCredentials) error {
	if s == nil || account == nil || creds == nil {
		return fmt.Errorf("deveco refresher unavailable")
	}
	return sharedDevEcoTokenRefresher.refreshAndApply(account, s.accountRepo, s.httpUpstream, time.Now(), creds)
}

// forceRefresh 无视冷却窗口直接换票（401 自愈路径）。
// 401 意味着手里的票已失效，缓存里的票同样失效：先作废缓存再真实换票，
// 避免自愈路径被缓存命中「假成功」。
func (r *devecoTokenRefresher) forceRefresh(account *Account, repo AccountRepository, upstream HTTPUpstream) error {
	if account != nil {
		r.invalidateCache(account.ID)
	}
	return r.refresh(account, repo, upstream, time.Now())
}

// refreshAndApply 刷新成功后把新凭据回灌到调用方持有的 creds，确保出站立即用上新票。
// 这是阻断级修复：此前 refresh 只更新 account.Credentials 并落库，调用方 creds 仍是旧票，
// 导致 accessToken 缺失/过期时明明换票成功，实际出站仍是旧/空 Bearer。
func (r *devecoTokenRefresher) refreshAndApply(account *Account, repo AccountRepository, upstream HTTPUpstream, now time.Time, creds *DevEcoCredentials) error {
	if err := r.refresh(account, repo, upstream, now); err != nil {
		return err
	}
	if creds != nil && account != nil {
		*creds = account.GetDevEcoCredentials()
	}
	return nil
}

// refresh 执行一次换票：账号串行锁 → 缓存/冷却检查 → jwtToken 校验接口换新票 → 回写凭据。
//
// 换票结果在 devecoTokenCacheTTL 内复用：jwToken/check 每次调用都会轮换 accessToken，
// 高频重复换票会白白作废在途票（403/401 风暴），与客户端「过期才刷」语义对齐。
func (r *devecoTokenRefresher) refresh(account *Account, repo AccountRepository, upstream HTTPUpstream, now time.Time) error {
	if account == nil {
		return fmt.Errorf("nil account")
	}
	// 同一账号的换票全程串行：避免并发 401 重复换票与写入竞争。
	lock := r.accountLock(account.ID)
	lock.Lock()
	defer lock.Unlock()

	jwtToken := strings.TrimSpace(account.GetCredential("jwtToken"))
	if jwtToken == "" {
		return fmt.Errorf("deveco account %d has no jwtToken credential", account.ID)
	}
	r.mu.Lock()
	if until, ok := r.cooledDown[account.ID]; ok && now.Before(until) {
		r.mu.Unlock()
		return fmt.Errorf("deveco token refresh cooling down for account %d", account.ID)
	}
	delete(r.cooledDown, account.ID)
	r.mu.Unlock()

	// 缓存命中：直接复用最近一次换票结果（含回灌账号内存凭据，使 GetDevEcoCredentials
	// 立刻拿到同一张票），不打上游。
	if entry, ok := r.cached(account.ID, now); ok {
		r.applyCached(account, entry)
		return nil
	}

	// 安全：jwtToken 是长期票，绝不能发往管理员可控的 base_url。
	// 换票端点固定使用官方域（与客户端一致），忽略凭据里的 base_url 覆盖。
	baseURL := DefaultDevEcoBaseURL
	proxyURL := ""
	if account.ProxyID != nil && account.Proxy != nil {
		proxyURL = account.Proxy.URL()
	}

	result, err := devecoCheckJWTToken(context.Background(), baseURL, jwtToken, proxyURL, upstream)
	if err != nil {
		r.mu.Lock()
		if r.cooledDown == nil {
			r.cooledDown = map[int64]time.Time{}
		}
		r.cooledDown[account.ID] = time.Now().Add(devecoRefreshCooldown)
		r.mu.Unlock()
		// force 刷新失败但手里还有旧票：保留旧票可用（回退路径），作废缓存防陈旧票粘住。
		r.invalidateCache(account.ID)
		return err
	}

	// 回写凭据：新 accessToken / refreshToken / expires_at（30 分钟）。
	updated := shallowCopyMap(account.Credentials)
	updated["accessToken"] = result.AccessToken
	if result.RefreshToken != "" {
		updated["refreshToken"] = result.RefreshToken
	}
	updated["expires_at"] = strconv.FormatInt(now.Add(DevEcoAccessTokenTTL).UnixMilli(), 10)
	if userID := devecoJWTUserID(jwtToken); userID != "" {
		if _, ok := updated["userId"]; !ok {
			updated["userId"] = userID
		}
	}
	r.storeCache(account.ID, devecoTokenCacheEntry{
		accessToken:  result.AccessToken,
		refreshToken: result.RefreshToken,
		expiresAtMs:  now.Add(DevEcoAccessTokenTTL).UnixMilli(),
		cachedAt:     now,
	})
	if err := persistAccountCredentials(context.Background(), repo, account, updated); err != nil {
		// 落库失败不阻断本次请求：内存凭据已更新（persistAccountCredentials 先改内存）。
		_ = err
	}
	return nil
}

// applyCached 把缓存的换票结果回灌账号内存凭据（不落库——落库在真实换票时已完成；
// 这里只是让 GetDevEcoCredentials 立刻读到与缓存一致的票）。
func (r *devecoTokenRefresher) applyCached(account *Account, entry devecoTokenCacheEntry) {
	if account == nil || strings.TrimSpace(entry.accessToken) == "" {
		return
	}
	updated := shallowCopyMap(account.Credentials)
	if updated == nil {
		updated = map[string]any{}
	}
	updated["accessToken"] = entry.accessToken
	if entry.refreshToken != "" {
		updated["refreshToken"] = entry.refreshToken
	}
	if entry.expiresAtMs > 0 {
		updated["expires_at"] = strconv.FormatInt(entry.expiresAtMs, 10)
	}
	account.Credentials = updated
}

// devecoTokenCheckResult jwToken/check 响应的归一化结果。
type devecoTokenCheckResult struct {
	AccessToken  string
	RefreshToken string
	IsRealName   bool
	NationalCode string
}

// devecoCheckJWTToken 调 jwToken/check（refresh=true）换新 accessToken。
func devecoCheckJWTToken(ctx context.Context, baseURL, jwtToken, proxyURL string, upstream HTTPUpstream) (*devecoTokenCheckResult, error) {
	targetURL := strings.TrimRight(baseURL, "/") + devecoJWTCheckPath
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, targetURL, nil)
	if err != nil {
		return nil, fmt.Errorf("build deveco token check request: %w", err)
	}
	req.Header.Set("refresh", "true")
	req.Header.Set("jwtToken", strings.TrimSpace(jwtToken))
	req.Header.Set("User-Agent", defaultDevEcoUserAgent)
	req.Header.Set("Accept", "application/json")

	resp, err := upstream.Do(req, proxyURL, 0, 1)
	if err != nil {
		return nil, fmt.Errorf("request deveco token check: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, fmt.Errorf("read deveco token check response: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("deveco token check returned %d: %s", resp.StatusCode, devecoTruncateForError(string(body)))
	}
	var payload struct {
		Status   bool `json:"status"`
		UserInfo *struct {
			AccessToken  string `json:"accessToken"`
			RefreshToken string `json:"refreshToken"`
			RealName     any    `json:"realName"`
			NationalCode string `json:"nationalCode"`
		} `json:"userInfo"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return nil, fmt.Errorf("parse deveco token check response: %w", err)
	}
	if !payload.Status || payload.UserInfo == nil || strings.TrimSpace(payload.UserInfo.AccessToken) == "" {
		return nil, fmt.Errorf("deveco token check rejected the jwtToken (re-login required)")
	}
	return &devecoTokenCheckResult{
		AccessToken:  strings.TrimSpace(payload.UserInfo.AccessToken),
		RefreshToken: strings.TrimSpace(payload.UserInfo.RefreshToken),
		IsRealName:   fmt.Sprintf("%v", payload.UserInfo.RealName) == "true",
		NationalCode: strings.TrimSpace(strings.ToUpper(payload.UserInfo.NationalCode)),
	}, nil
}