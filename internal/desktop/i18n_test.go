package desktop

import (
	"regexp"
	"slices"
	"strings"
	"testing"
)

var formatVerbPattern = regexp.MustCompile(`%(\[\d+\])?[-+# 0]*(\*|\d+)?(\.(\*|\d+))?[vTtbcdoOqxXUeEfFgGsp%]`)

func extractFormatVerbs(tmpl string) []string {
	matches := formatVerbPattern.FindAllString(tmpl, -1)
	verbs := make([]string, 0, len(matches))
	for _, m := range matches {
		if m == "%%" {
			continue
		}
		verbs = append(verbs, m)
	}
	return verbs
}

func TestTrayCatalogAlignment(t *testing.T) {
	t.Parallel()
	enDict, ok := trayCatalog[LocaleEN]
	if !ok {
		t.Fatalf("missing %q catalog", LocaleEN)
	}
	zhDict, ok := trayCatalog[LocaleZHCN]
	if !ok {
		t.Fatalf("missing %q catalog", LocaleZHCN)
	}
	if len(enDict) == 0 {
		t.Fatalf("%q catalog must not be empty", LocaleEN)
	}

	for key, enVal := range enDict {
		if strings.TrimSpace(enVal) == "" {
			t.Errorf("en catalog key %q has empty value", key)
		}
		zhVal, exists := zhDict[key]
		if !exists {
			t.Errorf("zh-CN catalog is missing key %q", key)
			continue
		}
		if strings.TrimSpace(zhVal) == "" {
			t.Errorf("zh-CN catalog key %q has empty value", key)
		}
		enVerbs := extractFormatVerbs(enVal)
		zhVerbs := extractFormatVerbs(zhVal)
		if !slices.Equal(enVerbs, zhVerbs) {
			t.Errorf("key %q format verbs mismatch: en=%v zh-CN=%v", key, enVerbs, zhVerbs)
		}
	}

	for key := range zhDict {
		if _, exists := enDict[key]; !exists {
			t.Errorf("zh-CN catalog has extra key %q missing from en catalog", key)
		}
	}
}

func TestNormalizeLocale(t *testing.T) {
	t.Parallel()
	cases := []struct {
		raw  string
		want string
	}{
		{raw: "", want: LocaleEN},
		{raw: "   ", want: LocaleEN},
		{raw: "en", want: LocaleEN},
		{raw: "en-US", want: LocaleEN},
		{raw: "en_US.UTF-8", want: LocaleEN},
		{raw: "C", want: LocaleEN},
		{raw: "POSIX", want: LocaleEN},
		{raw: "ja_JP.UTF-8", want: LocaleEN},
		{raw: "fr-FR", want: LocaleEN},
		{raw: "zh", want: LocaleZHCN},
		{raw: "ZH", want: LocaleZHCN},
		{raw: "zh-CN", want: LocaleZHCN},
		{raw: "zh-cn", want: LocaleZHCN},
		{raw: "zh_CN.UTF-8", want: LocaleZHCN},
		{raw: "zh-TW", want: LocaleZHCN},
		{raw: "zh-HK", want: LocaleZHCN},
		{raw: "zh_Hans_CN@euro", want: LocaleZHCN},
		{raw: "  zh-SG  ", want: LocaleZHCN},
	}

	for _, tc := range cases {
		if got := NormalizeLocale(tc.raw); got != tc.want {
			t.Errorf("NormalizeLocale(%q) = %q, want %q", tc.raw, got, tc.want)
		}
	}
}

func TestDetectSystemLocale(t *testing.T) {
	cases := []struct {
		name       string
		askifyLang string
		lcAll      string
		lcMessages string
		lang       string
		want       string
	}{
		{
			name: "all_empty_defaults_to_en",
			want: LocaleEN,
		},
		{
			name: "lang_zh_cn",
			lang: "zh_CN.UTF-8",
			want: LocaleZHCN,
		},
		{
			name: "lang_en_us",
			lang: "en_US.UTF-8",
			want: LocaleEN,
		},
		{
			name:       "lc_messages_overrides_lang",
			lcMessages: "zh_TW.UTF-8",
			lang:       "en_US.UTF-8",
			want:       LocaleZHCN,
		},
		{
			name:       "lc_all_overrides_lc_messages_and_lang",
			lcAll:      "C",
			lcMessages: "zh_CN.UTF-8",
			lang:       "zh_CN.UTF-8",
			want:       LocaleEN,
		},
		{
			name:       "askify_lang_overrides_all_with_en",
			askifyLang: "en",
			lcAll:      "zh_CN.UTF-8",
			lcMessages: "zh_CN.UTF-8",
			lang:       "zh_CN.UTF-8",
			want:       LocaleEN,
		},
		{
			name:       "askify_lang_overrides_all_with_zh",
			askifyLang: "zh-CN",
			lcAll:      "en_US.UTF-8",
			lcMessages: "en_US.UTF-8",
			lang:       "en_US.UTF-8",
			want:       LocaleZHCN,
		},
		{
			name:       "whitespace_env_falls_through",
			askifyLang: "   ",
			lcAll:      "\t",
			lcMessages: "",
			lang:       "zh_CN.UTF-8",
			want:       LocaleZHCN,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			origDetect := detectOSLocaleFn
			detectOSLocaleFn = func() string { return "" }
			t.Cleanup(func() { detectOSLocaleFn = origDetect })

			t.Setenv("ASKIFY_LANG", tc.askifyLang)
			t.Setenv("LC_ALL", tc.lcAll)
			t.Setenv("LC_MESSAGES", tc.lcMessages)
			t.Setenv("LANG", tc.lang)

			if got := DetectSystemLocale(); got != tc.want {
				t.Fatalf("DetectSystemLocale() = %q, want %q", got, tc.want)
			}
		})
	}

	t.Run("os_locale_fallback_when_env_empty", func(t *testing.T) {
		origDetect := detectOSLocaleFn
		detectOSLocaleFn = func() string { return "zh-CN" }
		t.Cleanup(func() { detectOSLocaleFn = origDetect })

		t.Setenv("ASKIFY_LANG", "")
		t.Setenv("LC_ALL", "")
		t.Setenv("LC_MESSAGES", "")
		t.Setenv("LANG", "")

		if got := DetectSystemLocale(); got != LocaleZHCN {
			t.Fatalf("DetectSystemLocale() = %q, want %q", got, LocaleZHCN)
		}
	})
}

func TestTrayTextFormattingAndFallback(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name   string
		locale string
		key    string
		args   []any
		want   string
	}{
		{
			name:   "zh_static",
			locale: "zh_CN.UTF-8",
			key:    "tray.open_workbench",
			want:   "打开工作台",
		},
		{
			name:   "en_static",
			locale: "en-US",
			key:    "tray.open_workbench",
			want:   "Open Workbench",
		},
		{
			name:   "unknown_locale_falls_back_to_en",
			locale: "de-DE",
			key:    "popup.title",
			want:   "askify Notification",
		},
		{
			name:   "zh_single_int_placeholder",
			locale: LocaleZHCN,
			key:    "tray.open_workbench.pending",
			args:   []any{3},
			want:   "打开工作台（3 待办）",
		},
		{
			name:   "en_single_int_placeholder",
			locale: LocaleEN,
			key:    "tray.open_workbench.pending",
			args:   []any{3},
			want:   "Open Workbench (3 Pending)",
		},
		{
			name:   "zh_percent_escape_placeholder",
			locale: LocaleZHCN,
			key:    "tray.update.downloading",
			args:   []any{68},
			want:   "正在下载更新（68%）…",
		},
		{
			name:   "en_percent_escape_placeholder",
			locale: LocaleEN,
			key:    "tray.update.downloading",
			args:   []any{68},
			want:   "Downloading Update (68%)…",
		},
		{
			name:   "zh_multi_placeholders",
			locale: LocaleZHCN,
			key:    "tray.tools.cache_stats",
			args:   []any{"12.5 MiB", "512.0 MiB", 42},
			want:   "缓存：12.5 MiB / 512.0 MiB（42 项）",
		},
		{
			name:   "en_multi_placeholders",
			locale: LocaleEN,
			key:    "tray.tools.cache_stats",
			args:   []any{"12.5 MiB", "512.0 MiB", 42},
			want:   "Cache: 12.5 MiB / 512.0 MiB (42 items)",
		},
		{
			name:   "en_two_string_placeholders",
			locale: LocaleEN,
			key:    "notify.update_available.body_with_notes",
			args:   []any{"v1.2.3", "Bug fixes"},
			want:   "Detected v1.2.3: Bug fixes (click the tray update item again to update and restart automatically).",
		},
		{
			name:   "unknown_key_returns_key",
			locale: LocaleZHCN,
			key:    "tray.nonexistent.key",
			args:   []any{"ignored"},
			want:   "tray.nonexistent.key",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := TrayText(tc.locale, tc.key, tc.args...); got != tc.want {
				t.Fatalf("TrayText(%q, %q, %v) = %q, want %q", tc.locale, tc.key, tc.args, got, tc.want)
			}
		})
	}
}
