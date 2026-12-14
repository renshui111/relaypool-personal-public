package store

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

// Account is the durable record of one upstream account.
//
// Runtime scheduling state (in-flight counters, live cooldown deadlines) lives
// in the in-memory pool, not here. Only what must survive a restart is stored.
//
// NOTE on the armor_preset column: migration 003 added it when a preset could be
// bound to an account. Selection is now by requested MODEL (see internal/armor),
// so the column is no longer read or written. It is deliberately NOT dropped:
// the migration checksum guard makes editing an applied migration fatal, and
// dropping a column would buy nothing but a schema-history risk.
type Account struct {
	ID        string
	Name      string
	RemoteUID string
	Provider  string // workbuddy | qoder | trae
	Region    string // cn | global
	AuthType  string
	// 只读凭证元数据；查询账号不解密、不返回凭证正文。
	HasCredential          bool
	CredentialRevoked      bool
	CredentialExpiresAt    time.Time
	CredentialFormat       string
	CredentialNickname     string
	CredentialDomain       string
	CredentialEnterpriseID string
	CredentialUpdatedAt    time.Time
	Enabled                bool
	// MaxInflight caps concurrent requests routed to this account. Zero
	// means "use the pool default".
	MaxInflight int
	Priority    int
	// Weight biases weighted-round-robin. It is NOT a hard quota: with equal
	// weights the pool degrades to plain round-robin.
	Weight        int
	Status        string
	LastError     string
	LastErrorKind string
	CooldownUntil time.Time
	// QuotaScope 为 shared、account 或 model，决定额度耗尽后是否换号。
	QuotaScope string
	QuotaGroup string
	// QuotaExpiresAt 是额度包到期时间，与登录令牌有效期无关；零值表示未知。
	QuotaExpiresAt time.Time
	Runtime        AccountRuntime

	// DropSystemPrompt strips the caller's system message before relaying.
	// Defaults on: a client-controlled system prompt is the usual source of
	// upstream content-filter rejections.
	DropSystemPrompt bool
	AutoCheckin      bool

	LastCheckinAt     time.Time
	LastCheckinStatus string
	LastCheckinMsg    string

	CreatedAt time.Time
	UpdatedAt time.Time
}

// Credential is the opaque provider credential blob plus the metadata needed
// to display it. Format tells the provider package how to decode payload.
type Credential struct {
	AccountID    string
	RemoteUID    string
	Provider     string
	Region       string
	Format       string
	AuthType     string
	Payload      []byte
	Revoked      bool
	Nickname     string
	Domain       string
	EnterpriseID string
	ExpiresAt    time.Time
	UpdatedAt    time.Time
}

// NewAccountID returns a fresh acc_<12 hex> identifier.
func NewAccountID() (string, error) {
	var raw [6]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", fmt.Errorf("store: generate account id: %w", err)
	}
	return "acc_" + hex.EncodeToString(raw[:]), nil
}

const accountColumns = `id, name, remote_uid, provider, provider_region, auth_type, enabled,
  max_inflight, priority, weight, status, last_error, last_error_kind, cooldown_until,
  drop_system_prompt, auto_checkin, last_checkin_at, last_checkin_status, last_checkin_msg,
  armor_preset, created_at, updated_at, pool_runtime, quota_scope, quota_group, quota_expires_at`

const accountJoinedColumns = `accounts.id, accounts.name, accounts.remote_uid, accounts.provider, accounts.provider_region, accounts.auth_type, accounts.enabled,
  accounts.max_inflight, accounts.priority, accounts.weight, accounts.status, accounts.last_error, accounts.last_error_kind, accounts.cooldown_until,
  accounts.drop_system_prompt, accounts.auto_checkin, accounts.last_checkin_at, accounts.last_checkin_status, accounts.last_checkin_msg,
  accounts.armor_preset, accounts.created_at, accounts.updated_at, accounts.pool_runtime, accounts.quota_scope, accounts.quota_group, accounts.quota_expires_at,
  (ac.account_id IS NOT NULL), COALESCE(cm.expires_at, ''), COALESCE(ac.format, ''),
  COALESCE(cm.nickname, ''), COALESCE(cm.domain, ''), COALESCE(cm.enterprise_id, ''),
  COALESCE(NULLIF(ac.updated_at, ''), COALESCE(cm.updated_at, '')), COALESCE(ac.revoked,0)`

const accountJoinedFrom = ` FROM accounts
  LEFT JOIN account_credentials ac ON ac.account_id = accounts.id
  LEFT JOIN credential_metadata cm ON cm.account_id = accounts.id`

// CreateAccount inserts a new account row and returns it as stored.
//
// It RETURNS the stored account rather than mutating the caller's value. The
// earlier signature took Account by value, so a generated ID never reached the
// caller, and the API layer had to re-read "the newest row with this
// provider and region" to learn the ID. That re-read is racy: two concurrent
// creates of the same provider and region could both resolve to the same row,
// and a credential attached at creation time would be written against an empty
// account ID.
func (s *Store) CreateAccount(ctx context.Context, a Account) (Account, error) {
	if strings.TrimSpace(a.ID) == "" {
		id, err := NewAccountID()
		if err != nil {
			return Account{}, err
		}
		a.ID = id
	}
	if strings.TrimSpace(a.Name) == "" {
		a.Name = a.ID
	}
	if strings.TrimSpace(a.Provider) == "" {
		a.Provider = "workbuddy"
	}
	if strings.TrimSpace(a.Region) == "" {
		a.Region = "cn"
	}
	if a.MaxInflight < 0 {
		return Account{}, fmt.Errorf("账号并发上限不能为负数")
	}
	if a.QuotaScope == "" {
		a.QuotaScope = "shared"
	}
	if !validQuotaScope(a.QuotaScope) {
		return Account{}, fmt.Errorf("额度范围必须是 shared、account 或 model")
	}
	if a.Weight <= 0 {
		if a.Weight < 0 {
			return Account{}, fmt.Errorf("账号权重不能为负数")
		}
		a.Weight = 50
	}
	if a.Weight > 1000000 {
		return Account{}, fmt.Errorf("账号权重不能超过 1000000")
	}
	if strings.TrimSpace(a.Status) == "" {
		a.Status = "offline"
	}
	stamp := now()
	_, err := s.db.ExecContext(ctx, `
INSERT INTO accounts (`+accountColumns+`)
VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		a.ID, a.Name, a.RemoteUID, a.Provider, a.Region, a.AuthType, boolToInt(a.Enabled),
		a.MaxInflight, a.Priority, a.Weight, a.Status, a.LastError, a.LastErrorKind,
		formatTime(a.CooldownUntil), boolToInt(a.DropSystemPrompt), boolToInt(a.AutoCheckin),
		// The last three values are last_checkin_at/status/msg, then
		// armor_preset and the timestamps. armor_preset is written empty
		// because selection is by model now; the column is kept so the schema
		// history stays untouched.
		"", "", "", "", stamp, stamp, "{}", a.QuotaScope, a.QuotaGroup, formatTime(a.QuotaExpiresAt))
	if err != nil {
		return Account{}, fmt.Errorf("store: create account %s: %w", a.ID, err)
	}
	// Report back the row as stored so the caller has the generated ID and the
	// normalized defaults without a second query.
	a.CreatedAt = parseTime(stamp)
	a.UpdatedAt = a.CreatedAt
	return a, nil
}

// UpdateAccount writes back the mutable account fields.
//
// Cooldown, status and last-error are deliberately excluded: those are
// runtime facts owned by the pool, and persisting a stale copy here would let
// a restart resurrect a cooldown that already expired.
func (s *Store) UpdateAccount(ctx context.Context, a Account) error {
	if a.MaxInflight < 0 || a.Weight < 1 || a.Weight > 1000000 || !validQuotaScope(a.QuotaScope) {
		return fmt.Errorf("账号并发、权重或额度范围无效")
	}
	res, err := s.db.ExecContext(ctx, `
UPDATE accounts SET
  name = ?, remote_uid = ?, provider = ?, provider_region = ?, auth_type = ?,
  enabled = ?, max_inflight = ?, priority = ?, weight = ?,
  drop_system_prompt = ?, auto_checkin = ?, updated_at = ?, quota_scope = ?, quota_group = ?, quota_expires_at = ?
WHERE id = ?`,
		a.Name, a.RemoteUID, a.Provider, a.Region, a.AuthType,
		boolToInt(a.Enabled), a.MaxInflight, a.Priority, a.Weight,
		boolToInt(a.DropSystemPrompt), boolToInt(a.AutoCheckin), now(), a.QuotaScope, a.QuotaGroup, formatTime(a.QuotaExpiresAt), a.ID)
	if err != nil {
		return fmt.Errorf("store: update account %s: %w", a.ID, err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return fmt.Errorf("store: update account %s: %w", a.ID, ErrNotFound)
	}
	return nil
}

// SetAccountEnabled flips the enabled flag without touching other fields.
func (s *Store) SetAccountEnabled(ctx context.Context, id string, enabled bool) error {
	res, err := s.db.ExecContext(ctx,
		`UPDATE accounts SET enabled = ?, updated_at = ? WHERE id = ?`,
		boolToInt(enabled), now(), id)
	if err != nil {
		return fmt.Errorf("store: set account %s enabled: %w", id, err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return fmt.Errorf("store: set account %s enabled: %w", id, ErrNotFound)
	}
	return nil
}

// DeleteAccount removes an account. Credentials cascade via foreign key.
func (s *Store) DeleteAccount(ctx context.Context, id string) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM accounts WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("store: delete account %s: %w", id, err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return fmt.Errorf("store: delete account %s: %w", id, ErrNotFound)
	}
	return nil
}

// GetAccount loads one account by ID.
func (s *Store) GetAccount(ctx context.Context, id string) (Account, error) {
	row := s.db.QueryRowContext(ctx, `SELECT `+accountJoinedColumns+accountJoinedFrom+` WHERE accounts.id = ?`, id)
	a, err := scanAccount(row)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return Account{}, fmt.Errorf("store: account %s: %w", id, ErrNotFound)
		}
		return Account{}, fmt.Errorf("store: get account %s: %w", id, err)
	}
	return a, nil
}

// JobAccount contains the fields used by the timers. Do not load credentials,
// model lists or the complete per-model health history on each timer tick.
type JobAccount struct {
	ID, Name, Provider, Region, CredentialFormat string
	Enabled, AutoCheckin                         bool
	CredentialExpiresAt                          time.Time
	Binding                                      uint64
}

func (s *Store) ListJobAccounts(ctx context.Context) ([]JobAccount, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT a.id,a.name,a.provider,a.provider_region,a.enabled,a.auto_checkin,
 coalesce(c.format,''),coalesce(m.expires_at,''),coalesce(json_extract(nullif(a.pool_runtime,''),'$.binding'),0)
 FROM accounts a LEFT JOIN account_credentials c ON a.id=c.account_id
 LEFT JOIN credential_metadata m ON m.account_id=a.id
 WHERE coalesce(c.revoked,0)=0 ORDER BY a.provider,a.provider_region,a.id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []JobAccount
	for rows.Next() {
		var row JobAccount
		var expires string
		if err := rows.Scan(&row.ID, &row.Name, &row.Provider, &row.Region, &row.Enabled, &row.AutoCheckin, &row.CredentialFormat, &expires, &row.Binding); err != nil {
			return nil, err
		}
		row.CredentialExpiresAt = parseTime(expires)
		out = append(out, row)
	}
	return out, rows.Err()
}

// ListAccounts returns every account, enabled and disabled alike, ordered so
// the console shows a stable list.
func (s *Store) ListAccounts(ctx context.Context) ([]Account, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+accountJoinedColumns+accountJoinedFrom+` ORDER BY accounts.provider, accounts.provider_region, accounts.id`)
	if err != nil {
		return nil, fmt.Errorf("store: list accounts: %w", err)
	}
	defer rows.Close()

	var out []Account
	for rows.Next() {
		a, err := scanAccount(rows)
		if err != nil {
			return nil, fmt.Errorf("store: scan account: %w", err)
		}
		out = append(out, a)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: iterate accounts: %w", err)
	}
	return out, nil
}

// scanner is satisfied by both *sql.Row and *sql.Rows.
type scanner interface {
	Scan(dest ...any) error
}

func scanAccount(sc scanner) (Account, error) {
	var (
		a           Account
		enabled     int
		dropSystem  int
		autoCheckin int
		cooldownRaw sql.NullString
		lastCheckin string
		createdRaw  string
		updatedRaw  string
		// armorPreset is the legacy account-level preset column. It is scanned
		// into a discarded variable because the column still exists (the
		// migration is immutable) but selection is by model now.
		armorPreset          string
		runtimeRaw           string
		quotaExpiresRaw      string
		credentialExpiresRaw sql.NullString
		credentialUpdatedRaw string
	)
	if err := sc.Scan(
		&a.ID, &a.Name, &a.RemoteUID, &a.Provider, &a.Region, &a.AuthType, &enabled,
		&a.MaxInflight, &a.Priority, &a.Weight, &a.Status, &a.LastError, &a.LastErrorKind,
		&cooldownRaw, &dropSystem, &autoCheckin, &lastCheckin, &a.LastCheckinStatus,
		&a.LastCheckinMsg, &armorPreset, &createdRaw, &updatedRaw, &runtimeRaw, &a.QuotaScope, &a.QuotaGroup, &quotaExpiresRaw,
		&a.HasCredential, &credentialExpiresRaw, &a.CredentialFormat,
		&a.CredentialNickname, &a.CredentialDomain, &a.CredentialEnterpriseID, &credentialUpdatedRaw,
		&a.CredentialRevoked,
	); err != nil {
		return Account{}, err
	}
	if err := json.Unmarshal([]byte(runtimeRaw), &a.Runtime); err != nil {
		return Account{}, fmt.Errorf("账号 %s 的号池状态损坏：%w", a.ID, err)
	}
	a.Enabled = enabled != 0
	a.QuotaExpiresAt = parseTime(quotaExpiresRaw)
	a.CredentialExpiresAt = parseTime(credentialExpiresRaw.String)
	a.CredentialUpdatedAt = parseTime(credentialUpdatedRaw)
	a.DropSystemPrompt = dropSystem != 0
	a.AutoCheckin = autoCheckin != 0
	if cooldownRaw.Valid {
		a.CooldownUntil = parseTime(cooldownRaw.String)
	}
	a.LastCheckinAt = parseTime(lastCheckin)
	a.CreatedAt = parseTime(createdRaw)
	a.UpdatedAt = parseTime(updatedRaw)
	return a, nil
}

// UpdateAccountRuntime persists the pool's runtime health for one account.
//
// Only the three runtime columns are written: status, error and cooldown. The
// configuration columns are owned by the admin API and must not be clobbered by
// a scheduling update racing an operator's edit.
func (s *Store) UpdateAccountRuntime(ctx context.Context, id string, cooldownUntil time.Time, lastError, lastKind string) error {
	status := "ready"
	if !cooldownUntil.IsZero() && cooldownUntil.After(time.Now()) {
		status = "cooldown"
	}
	res, err := s.db.ExecContext(ctx, `
UPDATE accounts SET
  cooldown_until = ?, last_error = ?, last_error_kind = ?, status = ?, updated_at = ?
WHERE id = ?`,
		formatTime(cooldownUntil), lastError, lastKind, status, now(), id)
	if err != nil {
		return fmt.Errorf("store: update runtime state for %s: %w", id, err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return fmt.Errorf("store: update runtime state for %s: %w", id, ErrNotFound)
	}
	return nil
}

// UpsertCredential stores the credential blob and its display metadata.
func (s *Store) UpsertCredential(ctx context.Context, c Credential) error {
	return s.upsertCredential(ctx, c, false)
}

// ReplaceCredential invalidates previous verification in the credential transaction.
// Refreshing a token or editing the model list does not replace the identity.
func (s *Store) ReplaceCredential(ctx context.Context, c Credential) error {
	return s.upsertCredential(ctx, c, true)
}
func (s *Store) upsertCredential(ctx context.Context, c Credential, replace bool) error {
	if c.AuthType != "" && c.AuthType != "api_key" && c.AuthType != "oauth" {
		return fmt.Errorf("凭证类型无效")
	}
	payload, err := s.encryptCredential(c.AccountID, c.Payload)
	if err != nil {
		return err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("store: begin upsert credential: %w", err)
	}
	defer tx.Rollback()

	stamp := now()
	if _, err := tx.ExecContext(ctx, `
INSERT INTO account_credentials (account_id, format, payload, updated_at)
VALUES (?,?,?,?)
ON CONFLICT(account_id) DO UPDATE SET
  format = excluded.format, payload = excluded.payload, updated_at = excluded.updated_at,
  revoked = CASE WHEN ? THEN 0 ELSE account_credentials.revoked END`,
		c.AccountID, c.Format, payload, stamp, replace); err != nil {
		return fmt.Errorf("store: upsert credential for %s: %w", c.AccountID, err)
	}
	if _, err := tx.ExecContext(ctx, `
INSERT INTO credential_metadata (account_id, nickname, domain, enterprise_id, expires_at, updated_at)
VALUES (?,?,?,?,?,?)
ON CONFLICT(account_id) DO UPDATE SET
  nickname = excluded.nickname, domain = excluded.domain,
  enterprise_id = excluded.enterprise_id, expires_at = excluded.expires_at,
  updated_at = excluded.updated_at`,
		c.AccountID, c.Nickname, c.Domain, c.EnterpriseID, formatTime(c.ExpiresAt), stamp); err != nil {
		return fmt.Errorf("store: upsert credential metadata for %s: %w", c.AccountID, err)
	}
	// 凭证和类型、远端标识同一事务保存，避免替换到一半导致管理页与真实鉴权方式不一致。
	remoteUID := strings.TrimSpace(c.RemoteUID)
	if c.AuthType != "" && remoteUID != "" {
		if _, err := tx.ExecContext(ctx, `UPDATE accounts SET auth_type=?, remote_uid=?, updated_at=? WHERE id=?`, c.AuthType, remoteUID, stamp, c.AccountID); err != nil {
			return fmt.Errorf("更新凭证元数据失败：%w", err)
		}
	} else if c.AuthType != "" {
		if _, err := tx.ExecContext(ctx, `UPDATE accounts SET auth_type=?, updated_at=? WHERE id=?`, c.AuthType, stamp, c.AccountID); err != nil {
			return fmt.Errorf("更新凭证类型失败：%w", err)
		}
	} else if remoteUID != "" {
		if _, err := tx.ExecContext(ctx, `UPDATE accounts SET remote_uid=?, updated_at=? WHERE id=?`, remoteUID, stamp, c.AccountID); err != nil {
			return fmt.Errorf("更新远端标识失败：%w", err)
		}
	}
	if replace {
		if _, err := tx.ExecContext(ctx, "DELETE FROM video_jobs WHERE account_id=?", c.AccountID); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM verification_plans WHERE account_id=?", c.AccountID); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE accounts SET pool_runtime=json_set(json_remove(coalesce(nullif(pool_runtime,''),'{}'),'$.proven_models'),'$.binding',coalesce(json_extract(nullif(pool_runtime,''),'$.binding'),0)+1) WHERE id=?`, c.AccountID); err != nil {
			return fmt.Errorf("reset verification: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("store: commit upsert credential for %s: %w", c.AccountID, err)
	}
	return nil
}

// GetCredential loads one credential blob.
func (s *Store) GetCredential(ctx context.Context, accountID string) (Credential, error) {
	out := Credential{AccountID: accountID}
	// updated_at is a TEXT column holding an RFC3339 string, so it must be
	// scanned into a string and parsed. Scanning it straight into a time.Time
	// fails at runtime, not at compile time: the driver hands back a string and
	// database/sql refuses the conversion.
	var updatedRaw, expiresRaw string
	err := s.db.QueryRowContext(ctx, `
SELECT c.format, c.payload, c.updated_at, c.revoked,
       COALESCE(m.nickname,''), COALESCE(m.domain,''), COALESCE(m.enterprise_id,''), COALESCE(m.expires_at,''),
       a.provider, a.provider_region
FROM account_credentials c
JOIN accounts a ON a.id = c.account_id
LEFT JOIN credential_metadata m ON m.account_id = c.account_id
WHERE c.account_id = ?`, accountID).Scan(
		&out.Format, &out.Payload, &updatedRaw, &out.Revoked,
		&out.Nickname, &out.Domain, &out.EnterpriseID, &expiresRaw, &out.Provider, &out.Region)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return Credential{}, fmt.Errorf("store: credential for %s: %w", accountID, ErrNotFound)
		}
		return Credential{}, fmt.Errorf("store: get credential for %s: %w", accountID, err)
	}
	out.UpdatedAt = parseTime(updatedRaw)
	out.Payload, err = s.decryptCredential(accountID, out.Payload)
	if err != nil {
		return Credential{}, err
	}
	out.ExpiresAt = parseTime(expiresRaw)
	return out, nil
}

// DeleteCredential removes a credential blob, leaving the account in place.
func (s *Store) DeleteCredential(ctx context.Context, accountID string) error {
	if _, err := s.db.ExecContext(ctx,
		`DELETE FROM account_credentials WHERE account_id = ?`, accountID); err != nil {
		return fmt.Errorf("store: delete credential for %s: %w", accountID, err)
	}
	if _, err := s.db.ExecContext(ctx,
		`DELETE FROM credential_metadata WHERE account_id = ?`, accountID); err != nil {
		return fmt.Errorf("store: delete credential metadata for %s: %w", accountID, err)
	}
	return nil
}

// RecordCheckin appends a check-in result and updates the account's summary
// columns in one transaction.
func (s *Store) RecordCheckin(ctx context.Context, accountID, status, message string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("store: begin record checkin: %w", err)
	}
	defer tx.Rollback()

	id, err := NewAccountID()
	if err != nil {
		return err
	}
	stamp := now()
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO checkin_records (id, account_id, status, message, created_at) VALUES (?,?,?,?,?)`,
		"ck_"+strings.TrimPrefix(id, "acc_"), accountID, status, message, stamp); err != nil {
		return fmt.Errorf("store: insert checkin record: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `
UPDATE accounts SET last_checkin_at = ?, last_checkin_status = ?, last_checkin_msg = ?, updated_at = ?
WHERE id = ?`, stamp, status, message, stamp, accountID); err != nil {
		return fmt.Errorf("store: update account checkin summary: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("store: commit checkin: %w", err)
	}
	return nil
}

// LastCheckinAt reports the timestamp of an account's most recent successful
// check-in. It is used to skip duplicate attempts within the same local day.
func (s *Store) LastCheckinAt(ctx context.Context, accountID string) (time.Time, error) {
	var raw sql.NullString
	err := s.db.QueryRowContext(ctx,
		`SELECT MAX(created_at) FROM checkin_records WHERE account_id = ? AND status IN ('success','already')`,
		accountID).Scan(&raw)
	if err != nil {
		return time.Time{}, fmt.Errorf("store: last checkin for %s: %w", accountID, err)
	}
	if !raw.Valid {
		return time.Time{}, nil
	}
	return parseTime(raw.String), nil
}

// ListCredentialsExcludingProvider batch-loads all credentials except excludeProvider
// in a single SQL query so pool reloads avoid N+1 per-account database queries.
func (s *Store) ListCredentialsExcludingProvider(ctx context.Context, excludeProvider string) (map[string]Credential, error) {
	rows, err := s.db.QueryContext(ctx, `
SELECT c.account_id, c.format, c.payload, c.updated_at,
       COALESCE(m.nickname,''), COALESCE(m.domain,''), COALESCE(m.enterprise_id,''), COALESCE(m.expires_at,''),
       a.provider, a.provider_region
FROM account_credentials c
JOIN accounts a ON a.id = c.account_id
LEFT JOIN credential_metadata m ON m.account_id = c.account_id
WHERE a.provider <> ?`, excludeProvider)
	if err != nil {
		return nil, fmt.Errorf("store: list credentials: %w", err)
	}
	defer rows.Close()

	out := map[string]Credential{}
	for rows.Next() {
		var (
			cred       Credential
			updatedRaw string
			expiresRaw string
		)
		if err := rows.Scan(
			&cred.AccountID, &cred.Format, &cred.Payload, &updatedRaw,
			&cred.Nickname, &cred.Domain, &cred.EnterpriseID, &expiresRaw,
			&cred.Provider, &cred.Region,
		); err != nil {
			return nil, fmt.Errorf("store: scan credential batch: %w", err)
		}
		plain, decErr := s.decryptCredential(cred.AccountID, cred.Payload)
		if decErr != nil {
			continue
		}
		cred.Payload = plain
		cred.UpdatedAt = parseTime(updatedRaw)
		cred.ExpiresAt = parseTime(expiresRaw)
		out[cred.AccountID] = cred
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: iterate credentials: %w", err)
	}
	return out, nil
}

// CheckinRecord represents one persisted daily claim / check-in attempt.
type CheckinRecord struct {
	ID        string    `json:"id"`
	AccountID string    `json:"account_id"`
	Status    string    `json:"status"`
	Message   string    `json:"message"`
	CreatedAt time.Time `json:"created_at"`
}

// ListCheckinRecords returns the most recent check-in records for an account.
func (s *Store) ListCheckinRecords(ctx context.Context, accountID string, limit int) ([]CheckinRecord, error) {
	if limit <= 0 {
		limit = 10
	} else if limit > 50 {
		limit = 50
	}
	rows, err := s.db.QueryContext(ctx, `
SELECT id, account_id, status, message, created_at
FROM checkin_records
WHERE account_id = ?
ORDER BY created_at DESC, id DESC
LIMIT ?`, accountID, limit)
	if err != nil {
		return nil, fmt.Errorf("store: list checkin records for %s: %w", accountID, err)
	}
	defer rows.Close()

	out := []CheckinRecord{}
	for rows.Next() {
		var (
			rec        CheckinRecord
			createdRaw string
		)
		if err := rows.Scan(&rec.ID, &rec.AccountID, &rec.Status, &rec.Message, &createdRaw); err != nil {
			return nil, fmt.Errorf("store: scan checkin record: %w", err)
		}
		rec.CreatedAt = parseTime(createdRaw)
		out = append(out, rec)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: iterate checkin records: %w", err)
	}
	return out, nil
}

func boolToInt(v bool) int {
	if v {
		return 1
	}
	return 0
}
