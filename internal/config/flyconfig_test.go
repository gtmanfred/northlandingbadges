package config_test

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

func readRepoFile(t *testing.T, rel string) string {
	t.Helper()
	data, err := os.ReadFile("../../" + rel)
	if err != nil {
		t.Fatalf("read %s: %v", rel, err)
	}
	return string(data)
}

func firstMatch(t *testing.T, name, text, pattern string) string {
	t.Helper()
	m := regexp.MustCompile(pattern).FindStringSubmatch(text)
	if m == nil {
		t.Fatalf("%s: no match for %s", name, pattern)
	}
	return m[1]
}

var commentLine = regexp.MustCompile(`(?m)^\s*#.*$`)

func stripComments(s string) string { return commentLine.ReplaceAllString(s, "") }

// A review app reads real DiscGolfScene data and uses real SMTP credentials, so
// its config and workflow must make it structurally unable to mail members, to
// deploy over production, or to receive secrets from a fork. Comments are stripped
// first so a comment can never satisfy (or trip) a check.
func TestReviewAppCannotGoLiveOrTouchProduction(t *testing.T) {
	t.Parallel()
	prod := readRepoFile(t, "fly.toml")
	review := stripComments(readRepoFile(t, "fly.review.toml"))
	wf := stripComments(readRepoFile(t, ".github/workflows/review-app.yml"))

	if !regexp.MustCompile(`(?m)^\s*EMAIL_MODE\s*=\s*"allowlist"\s*$`).MatchString(review) {
		t.Error(`fly.review.toml must pin EMAIL_MODE = "allowlist" in [env]`)
	}
	if n := len(regexp.MustCompile(`(?m)^\s*EMAIL_MODE\s*=`).FindAllString(review, -1)); n != 1 {
		t.Errorf("fly.review.toml must assign EMAIL_MODE exactly once, found %d", n)
	}
	if regexp.MustCompile(`(?m)^\s*EMAIL_MODE\s*=`).MatchString(wf) || strings.Contains(wf, "EMAIL_MODE") {
		t.Error("workflow must not set or pass EMAIL_MODE: it is pinned in fly.review.toml and must not be overridable by a secret")
	}
	if regexp.MustCompile(`(?m)^\s*app\s*=`).MatchString(review) {
		t.Error("fly.review.toml must not set app: a deploy without --app would then target it, and the name must come from the workflow")
	}
	if regexp.MustCompile(`(?m)^\s*BASE_URL\s*=`).MatchString(review) {
		t.Error("fly.review.toml must not set BASE_URL: it differs per PR and is passed as a secret by the workflow")
	}

	prodApp := firstMatch(t, "fly.toml", prod, `(?m)^app\s*=\s*"([^"]+)"`)
	appName := regexp.QuoteMeta(prodApp) + `-pr-\$\{\{ github\.event\.number \}\}`
	if !regexp.MustCompile(`(?m)^\s*name:\s*` + appName + `\s*$`).MatchString(wf) {
		t.Errorf("workflow must name the app %s-pr-<number>, never the production app", prodApp)
	}
	if !regexp.MustCompile(`BASE_URL=https://` + appName + `\.fly\.dev`).MatchString(wf) {
		t.Error("workflow BASE_URL must point at the PR's own app, or wallet links in review emails would hit another app")
	}
	if !regexp.MustCompile(`(?m)^\s*EMAIL_ALLOWLIST=\$\{\{ secrets\.REVIEW_EMAIL_ALLOWLIST \}\}\s*$`).MatchString(wf) {
		t.Error("workflow must pass EMAIL_ALLOWLIST from REVIEW_EMAIL_ALLOWLIST (allowlist mode refuses to start without it)")
	}
	if !regexp.MustCompile(`(?m)^\s*config:\s*fly\.review\.toml\s*$`).MatchString(wf) {
		t.Error("workflow must deploy with fly.review.toml, not fly.toml")
	}
	if strings.Contains(wf, "pull_request_target") {
		t.Error("workflow must use pull_request, not pull_request_target: the latter runs untrusted PR code with secrets")
	}
	if !regexp.MustCompile(`(?m)^    if: github\.event\.pull_request\.head\.repo\.full_name == github\.repository\s*$`).MatchString(wf) {
		t.Error("the job (not a step) must skip fork PRs, which must never receive the Fly token or DiscGolfScene credentials")
	}
}

// Production moved regions once already; a review app left behind in the old one
// would be a stranded volume and a different latency profile from what it tests.
func TestReviewAppRegionMatchesProduction(t *testing.T) {
	t.Parallel()
	prod := firstMatch(t, "fly.toml", stripComments(readRepoFile(t, "fly.toml")), `(?m)^primary_region\s*=\s*"([^"]+)"`)
	toml := firstMatch(t, "fly.review.toml", stripComments(readRepoFile(t, "fly.review.toml")), `(?m)^primary_region\s*=\s*"([^"]+)"`)
	wf := firstMatch(t, "review-app.yml", stripComments(readRepoFile(t, ".github/workflows/review-app.yml")), `(?m)^\s*region:\s*(\S+)\s*$`)
	if toml != prod || wf != prod {
		t.Errorf("regions differ: fly.toml %q, fly.review.toml %q, review-app.yml %q", prod, toml, wf)
	}
}

// The review action splits its secrets input on whitespace and re-parses it in a
// shell, so a password with $, #, quotes or a glob character arrives mangled. The
// passwords must reach Fly through flyctl's argv from step env vars instead; the
// action gets a placeholder so the app still boots until that step runs.
func TestReviewAppPasswordsBypassTheActionsSecretsInput(t *testing.T) {
	t.Parallel()
	wf := stripComments(readRepoFile(t, ".github/workflows/review-app.yml"))

	action, rest, ok := strings.Cut(wf, "secrets: >-")
	if !ok {
		t.Fatal("review-app.yml: action secrets input not found")
	}
	inputs, after, _ := strings.Cut(rest, "\n      - ")
	_ = action
	for _, name := range []string{"GMAIL_APP_PASSWORD", "DGS_PASSWORD"} {
		if strings.Contains(inputs, "secrets."+name) {
			t.Errorf("%s must not go through the action's secrets input (special characters are mangled)", name)
		}
		if !regexp.MustCompile(`(?m)^\s*` + name + `=[A-Za-z0-9_-]+\s*$`).MatchString(inputs) {
			t.Errorf("the action input must give %s a plain placeholder so the app boots before the real value is set", name)
		}
		if !strings.Contains(after, name+": ${{ secrets."+name+" }}") {
			t.Errorf("a later step must take %s from secrets into its own env", name)
		}
		if !strings.Contains(after, `"`+name+`=$`+name+`"`) {
			t.Errorf("a later step must run flyctl secrets set with \"%s=$%s\" (argv, quoted)", name, name)
		}
	}
	if !strings.Contains(after, "flyctl secrets set") || !strings.Contains(after, "if: github.event.action != 'closed'") {
		t.Error("the secrets step must run flyctl secrets set and be skipped when the PR closes")
	}
}
