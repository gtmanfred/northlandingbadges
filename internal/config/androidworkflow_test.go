package config_test

import (
	"strings"
	"testing"
)

// The Android workflow builds untrusted PR code, and the release job holds the
// signing key and write access to releases. The PR build must never see either,
// and the release must ship the production API URL. Comments are stripped first.
func TestAndroidWorkflowKeepsSigningAndWriteAccessOutOfPRBuilds(t *testing.T) {
	t.Parallel()
	wf := stripComments(readRepoFile(t, ".github/workflows/android.yml"))

	if strings.Contains(wf, "pull_request_target") {
		t.Error("android.yml must use pull_request, never pull_request_target: PR code would run with secrets")
	}
	if !strings.Contains(wf, "pull_request:") || !strings.Contains(wf, "tags:") || !strings.Contains(wf, `"v*"`) {
		t.Error(`android.yml must trigger on pull_request and on tags "v*"`)
	}

	pr, release, ok := strings.Cut(wf, "\n  release:\n")
	if !ok {
		t.Fatal("android.yml must have a job named release")
	}

	for _, banned := range []string{"secrets.", "contents: write", "environment:"} {
		if strings.Contains(pr, banned) {
			t.Errorf("everything before the release job (including the PR build) must not contain %q", banned)
		}
	}

	if !strings.Contains(release, "if: startsWith(github.ref, 'refs/tags/v')") {
		t.Error("release job must be gated on a v* tag ref")
	}
	if n := strings.Count(wf, "contents: write"); n != 1 {
		t.Errorf("contents: write must appear exactly once (release job only), found %d", n)
	}
	for _, name := range []string{"ANDROID_KEYSTORE_BASE64", "ANDROID_KEYSTORE_PASSWORD", "ANDROID_KEY_ALIAS", "ANDROID_KEY_PASSWORD"} {
		if !strings.Contains(release, "secrets."+name) {
			t.Errorf("release job must read secrets.%s to sign the APK", name)
		}
	}
	if !strings.Contains(release, "assembleRelease") {
		t.Error("release job must build assembleRelease, not a debug build")
	}
	if strings.Contains(release, "apiBaseUrl") {
		t.Error("release job must not override apiBaseUrl: a release ships the production default")
	}

	if !strings.Contains(pr, "if: github.event_name == 'pull_request'") {
		t.Error("PR build job must be gated on the pull_request event")
	}
	if !strings.Contains(pr, "-PapiBaseUrl=https://northlandingbadges-pr-${{ github.event.number }}.fly.dev") {
		t.Error("PR build must default the app to its own review app, like the review job")
	}
	if !strings.Contains(pr, "assembleDebug") || !strings.Contains(pr, "testDebugUnitTest") {
		t.Error("PR build must run the unit tests and build the debug APK")
	}
	if !strings.Contains(pr, "upload-artifact") {
		t.Error("PR build must upload the APK as a workflow artifact")
	}

	// The runner context does not exist at job level (only in steps), and GitHub
	// then rejects the whole file with a 0 second failed run.
	if head, _, ok := strings.Cut(release, "steps:"); ok && strings.Contains(head, "runner.") {
		t.Error("the release job's header (permissions, env) must not use the runner context; set paths inside steps")
	}
}
