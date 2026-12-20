// Package config loads and validates runtime configuration from the
// environment. Invalid combinations fail fast at startup (spec §4).
package config

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// EmailMode selects the outbound-mail delivery guard.
type EmailMode string

const (
	// ModeLive mails the real registrant. Default when EMAIL_MODE is unset.
	ModeLive EmailMode = "live"
	// ModeAllowlist mails only addresses in EMAIL_ALLOWLIST.
	ModeAllowlist EmailMode = "allowlist"
	// ModeRedirect mails everything to EMAIL_REDIRECT_TO.
	ModeRedirect EmailMode = "redirect"
	// ModeDryRun renders mail and sends nothing.
	ModeDryRun EmailMode = "dry_run"
)

// DefaultReplyTo is the membership inbox that replies to badge emails reach.
const DefaultReplyTo = "membership@northlanding.net"

// DefaultSMTPAddr is Gmail's submission endpoint (STARTTLS).
const DefaultSMTPAddr = "smtp.gmail.com:587"

// DefaultTimezone is North Landing Community's local timezone; all expiration wall
// clocks are computed in it.
const DefaultTimezone = "America/New_York"

// DefaultRosterTTL is how long the verify endpoint trusts a DiscGolfScene export
// snapshot before fetching a fresh one.
const DefaultRosterTTL = 5 * time.Minute

// Config is the fully validated runtime configuration.
type Config struct {
	Addr    string
	DBPath  string
	BaseURL string

	PollTriggerToken string
	WebhookSecret    string
	AdminToken       string

	EmailMode  EmailMode
	Allowlist  []string
	RedirectTo string

	GmailUser        string
	GmailAppPassword string
	SMTPAddr         string
	FromName         string
	// ReplyTo is the Reply-To address on badge emails (EMAIL_REPLY_TO), so replies
	// reach the membership inbox even though the From address is send-only.
	ReplyTo string

	ClubTimezone *time.Location

	DGS DGSConfig
	// RosterTTL bounds how stale a gate verification can be: a registration
	// removed on DiscGolfScene shows as invalid within this long.
	RosterTTL time.Duration
	Apple     AppleConfig
	Google    GoogleConfig
}

// DefaultDGSBaseURL is DiscGolfScene's origin. Overridable so tests can point the
// client at an httptest server.
const DefaultDGSBaseURL = "https://www.discgolfscene.com"

// DGSConfig addresses the club-admin CSV registration export.
//
// EventSlug and SeasonYear are updated by hand once a year, when the club
// publishes the next season's membership event. SeasonYear is explicit rather than
// parsed from the slug: season expiry depends on it, and guessing is worse than
// requiring one env var.
type DGSConfig struct {
	BaseURL    string
	EventSlug  string
	SeasonYear int
	Email      string
	Password   string
}

// Configured reports whether the export can be fetched.
func (d DGSConfig) Configured() bool {
	return d.EventSlug != "" && d.SeasonYear != 0 && d.Email != "" && d.Password != ""
}

// LoginURL is the sign-in form endpoint.
func (d DGSConfig) LoginURL() string { return d.base() + "/auth/sign-in" }

// ExportURL is the club-admin CSV export for the configured event.
func (d DGSConfig) ExportURL() string {
	return d.base() + "/tournaments/" + d.EventSlug + "/admin/registration-export"
}

func (d DGSConfig) base() string {
	if d.BaseURL == "" {
		return DefaultDGSBaseURL
	}
	return strings.TrimSuffix(d.BaseURL, "/")
}

// AppleConfig holds the Apple Wallet signing material.
type AppleConfig struct {
	PassTypeIdentifier string
	TeamIdentifier     string
	OrganizationName   string
	CertPEM            string
	KeyPEM             string
	KeyPassword        string
	WWDRPEM            string
}

// Configured reports whether .pkpass files can be signed.
func (a AppleConfig) Configured() bool {
	return a.PassTypeIdentifier != "" && a.TeamIdentifier != "" && a.CertPEM != "" && a.KeyPEM != ""
}

// GoogleMode is the GOOGLE_WALLET_ENABLED feature flag.
type GoogleMode string

const (
	// GoogleModeOn mints a Save-to-Google-Wallet link. Default when unset.
	GoogleModeOn GoogleMode = "on"
	// GoogleModeOff mints no link and shows a "TBD" placeholder in emails.
	GoogleModeOff GoogleMode = "off"
	// GoogleModeApple mints no Google link; the emailed Google Wallet button
	// points at the Apple .pkpass, which Google Wallet on Android can import.
	GoogleModeApple GoogleMode = "apple"
)

// GoogleConfig holds the Google Wallet issuer and service-account key.
type GoogleConfig struct {
	// Mode is the GOOGLE_WALLET_ENABLED flag: on (default), off, or apple. The
	// zero value behaves as on.
	Mode                GoogleMode
	IssuerID            string
	ClassID             string
	ServiceAccountEmail string
	KeyPEM              string
}

// Configured reports whether all Google Wallet credentials are present.
func (g GoogleConfig) Configured() bool {
	return g.IssuerID != "" && g.ClassID != "" && g.ServiceAccountEmail != "" && g.KeyPEM != ""
}

// Off reports whether the flag is off.
func (g GoogleConfig) Off() bool { return g.Mode == GoogleModeOff }

// ViaApplePass reports whether Google Wallet is served by the Apple .pkpass
// instead of a minted Google link. It needs no Google credentials.
func (g GoogleConfig) ViaApplePass() bool { return g.Mode == GoogleModeApple }

// Active reports whether Save-to-Google-Wallet links should be minted and
// emailed: the flag is on and credentials are present.
func (g GoogleConfig) Active() bool {
	return (g.Mode == "" || g.Mode == GoogleModeOn) && g.Configured()
}

// Getenv is the environment lookup, injected so tests need no process state.
type Getenv func(string) string

// Load reads configuration via getenv and validates it.
//
// Fail-fast rules (spec §4):
//   - EMAIL_MODE must be one of live|allowlist|redirect|dry_run
//   - allowlist mode requires a non-empty EMAIL_ALLOWLIST
//   - redirect mode requires EMAIL_REDIRECT_TO
//   - any mode that sends mail requires GMAIL_USER and GMAIL_APP_PASSWORD
//   - POLL_TRIGGER_TOKEN must be set, else the poll endpoint could never be used
//   - CLUB_TIMEZONE must resolve
func Load(getenv Getenv) (*Config, error) {
	if getenv == nil {
		return nil, errors.New("config: nil getenv")
	}
	get := func(key, fallback string) string {
		if v := strings.TrimSpace(getenv(key)); v != "" {
			return v
		}
		return fallback
	}

	cfg := &Config{
		Addr:             ":" + get("PORT", "8080"),
		DBPath:           get("DB_PATH", "/data/badges.db"),
		BaseURL:          strings.TrimSuffix(get("BASE_URL", "http://localhost:8080"), "/"),
		PollTriggerToken: get("POLL_TRIGGER_TOKEN", ""),
		WebhookSecret:    get("DGS_WEBHOOK_SECRET", ""),
		AdminToken:       get("ADMIN_TOKEN", ""),
		EmailMode:        EmailMode(strings.ToLower(get("EMAIL_MODE", string(ModeLive)))),
		Allowlist:        ParseAllowlist(getenv("EMAIL_ALLOWLIST")),
		RedirectTo:       NormalizeAddress(getenv("EMAIL_REDIRECT_TO")),
		GmailUser:        get("GMAIL_USER", ""),
		GmailAppPassword: getenv("GMAIL_APP_PASSWORD"),
		SMTPAddr:         get("SMTP_ADDR", DefaultSMTPAddr),
		FromName:         get("EMAIL_FROM_NAME", "North Landing Community"),
		ReplyTo:          NormalizeAddress(get("EMAIL_REPLY_TO", DefaultReplyTo)),
		DGS: DGSConfig{
			BaseURL:    get("DGS_BASE_URL", DefaultDGSBaseURL),
			EventSlug:  get("DGS_EVENT_SLUG", ""),
			SeasonYear: 0, // set below so a bad value fails fast
			Email:      get("DGS_EMAIL", ""),
			Password:   getenv("DGS_PASSWORD"),
		},
		Apple: AppleConfig{
			PassTypeIdentifier: get("APPLE_PASS_TYPE_ID", ""),
			TeamIdentifier:     get("APPLE_TEAM_ID", ""),
			OrganizationName:   get("APPLE_ORG_NAME", "North Landing Community"),
			CertPEM:            getenv("APPLE_CERT_PEM"),
			KeyPEM:             getenv("APPLE_KEY_PEM"),
			KeyPassword:        getenv("APPLE_KEY_PASSWORD"),
			WWDRPEM:            getenv("APPLE_WWDR_PEM"),
		},
		Google: GoogleConfig{
			IssuerID:            get("GOOGLE_ISSUER_ID", ""),
			ClassID:             get("GOOGLE_CLASS_ID", ""),
			ServiceAccountEmail: get("GOOGLE_SA_EMAIL", ""),
			KeyPEM:              getenv("GOOGLE_SA_KEY_PEM"),
		},
	}

	if port := getenv("PORT"); strings.TrimSpace(port) != "" {
		if _, err := strconv.Atoi(strings.TrimSpace(port)); err != nil {
			return nil, fmt.Errorf("config: PORT %q is not a number", port)
		}
	}

	if raw := strings.TrimSpace(getenv("DGS_SEASON_YEAR")); raw != "" {
		year, err := strconv.Atoi(raw)
		if err != nil {
			return nil, fmt.Errorf("config: DGS_SEASON_YEAR %q is not a number", raw)
		}
		cfg.DGS.SeasonYear = year
	}

	cfg.RosterTTL = DefaultRosterTTL
	if raw := strings.TrimSpace(getenv("ROSTER_TTL")); raw != "" {
		ttl, err := time.ParseDuration(raw)
		if err != nil || ttl <= 0 {
			return nil, fmt.Errorf("config: ROSTER_TTL %q is not a positive duration (for example 5m)", raw)
		}
		cfg.RosterTTL = ttl
	}

	switch raw := strings.ToLower(strings.TrimSpace(getenv("GOOGLE_WALLET_ENABLED"))); raw {
	case "", "1", "true", "yes", "on":
		cfg.Google.Mode = GoogleModeOn
	case "0", "false", "no", "off":
		cfg.Google.Mode = GoogleModeOff
	case "apple":
		cfg.Google.Mode = GoogleModeApple
	default:
		return nil, fmt.Errorf("config: GOOGLE_WALLET_ENABLED %q is not on|off|apple", getenv("GOOGLE_WALLET_ENABLED"))
	}

	loc, err := time.LoadLocation(get("CLUB_TIMEZONE", DefaultTimezone))
	if err != nil {
		return nil, fmt.Errorf("config: CLUB_TIMEZONE: %w", err)
	}
	cfg.ClubTimezone = loc

	if err := cfg.validate(); err != nil {
		return nil, err
	}
	return cfg, nil
}

// AdminSecret is the shared secret guarding the /admin endpoints. It falls back
// to the poll token — which validation already requires — so the endpoints are
// never unauthenticated, while ADMIN_TOKEN lets an operator hand out read/delete
// access without also handing out the scheduler's trigger.
func (c *Config) AdminSecret() string {
	if c.AdminToken != "" {
		return c.AdminToken
	}
	return c.PollTriggerToken
}

// SendsMail reports whether the configured mode can produce an SMTP send.
func (c *Config) SendsMail() bool { return c.EmailMode != ModeDryRun }

func (c *Config) validate() error {
	switch c.EmailMode {
	case ModeLive, ModeAllowlist, ModeRedirect, ModeDryRun:
	default:
		return fmt.Errorf("config: EMAIL_MODE %q is invalid (want live|allowlist|redirect|dry_run)", c.EmailMode)
	}

	if c.EmailMode == ModeAllowlist && len(c.Allowlist) == 0 {
		return errors.New("config: EMAIL_MODE=allowlist requires a non-empty EMAIL_ALLOWLIST")
	}
	if c.EmailMode == ModeRedirect && c.RedirectTo == "" {
		return errors.New("config: EMAIL_MODE=redirect requires EMAIL_REDIRECT_TO")
	}
	if c.PollTriggerToken == "" {
		return errors.New("config: POLL_TRIGGER_TOKEN is required")
	}
	if c.SendsMail() {
		if c.GmailUser == "" {
			return errors.New("config: GMAIL_USER is required unless EMAIL_MODE=dry_run")
		}
		if c.GmailAppPassword == "" {
			return errors.New("config: GMAIL_APP_PASSWORD is required unless EMAIL_MODE=dry_run")
		}
	}
	return nil
}

// ParseAllowlist splits a comma-separated allowlist, trimming whitespace and
// lowercasing so comparison is case-insensitive.
func ParseAllowlist(raw string) []string {
	var out []string
	for _, part := range strings.Split(raw, ",") {
		if addr := NormalizeAddress(part); addr != "" {
			out = append(out, addr)
		}
	}
	return out
}

// NormalizeAddress trims and lowercases an email address for comparison.
func NormalizeAddress(raw string) string {
	return strings.ToLower(strings.TrimSpace(raw))
}
