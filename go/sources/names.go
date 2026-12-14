package sources

import "strings"

// names are the known sources by host (any subdomain too), utm_source or
// Android app; the first match wins.
var names = []struct{ match, name string }{
	{"gemini.google.com", "Gemini"}, {"mail.google.com", "Gmail"}, {"com.google.android.gm", "Gmail"},
	{"com.google.android.googlequicksearchbox", "Google"}, {"youtube.com", "YouTube"}, {"youtu.be", "YouTube"},
	{"chatgpt.com", "ChatGPT"}, {"chat.openai.com", "ChatGPT"}, {"chatgpt", "ChatGPT"}, {"openai", "ChatGPT"},
	{"perplexity.ai", "Perplexity"}, {"perplexity", "Perplexity"}, {"claude.ai", "Claude"}, {"copilot.microsoft.com", "Copilot"}, {"copilot.com", "Copilot"},
	{"bing.com", "Bing"}, {"duckduckgo.com", "DuckDuckGo"}, {"search.yahoo.com", "Yahoo"},
	{"facebook.com", "Facebook"}, {"facebook", "Facebook"}, {"fb", "Facebook"}, {"instagram.com", "Instagram"}, {"instagram", "Instagram"}, {"ig", "Instagram"},
	{"t.me", "Telegram"}, {"web.telegram.org", "Telegram"}, {"org.telegram.messenger", "Telegram"}, {"telegram", "Telegram"},
	{"tiktok.com", "TikTok"}, {"tiktok", "TikTok"}, {"viber", "Viber"}, {"google", "Google"}, {"bing", "Bing"},
}

func named(text string) string {
	lower := bare(text)
	for _, n := range names {
		if lower == n.match || strings.Contains(n.match, ".") && strings.HasSuffix(lower, "."+n.match) {
			return n.name
		}
	}
	// Google's hosts end in every country: google.com.ua.
	if strings.HasPrefix(lower, "google.") {
		return "Google"
	}

	return text
}

var ads = map[string]string{
	"gclid": "Google Ads", "gbraid": "Google Ads", "wbraid": "Google Ads", "msclkid": "Microsoft Ads", "ttclid": "TikTok Ads",
}

// Name is the arrival's source in short: "Google", "ChatGPT", "Google Ads";
// direct for a direct visit.
func (a Arrival) Name(direct string) string {
	switch {
	case ads[a.Click] != "":
		return ads[a.Click]
	case a.Source != "":
		return named(a.Source)
	case a.Referrer != "":
		return named(a.Referrer)
	case a.Click == "fbclid":
		return "Facebook"
	}

	return direct
}

// Path is the arrivals' names in order, "Google → ChatGPT", one that repeats
// the previous written once; direct names a direct visit.
func Path(chain []Arrival, direct string) string {
	var out []string
	for _, a := range chain {
		if name := a.Name(direct); len(out) == 0 || out[len(out)-1] != name {
			out = append(out, name)
		}
	}

	return strings.Join(out, " → ")
}

// Detail is the arrival's source, its tags and the page it came to:
// "Google · source: newsletter · medium: email · /blog/first-post".
func (a Arrival) Detail(direct string) string {
	parts := []string{a.Name(direct)}
	for _, p := range []struct{ name, value string }{
		{"source", a.Source}, {"medium", a.Medium}, {"campaign", a.Campaign}, {"term", a.Term}, {"content", a.Content},
	} {
		if p.value != "" {
			parts = append(parts, p.name+": "+p.value)
		}
	}
	if a.Landing != "" {
		parts = append(parts, a.Landing)
	}

	return strings.Join(parts, " · ")
}
