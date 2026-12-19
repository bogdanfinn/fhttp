package cookiejar

import (
	"net/url"
	"reflect"
	"sort"
	"testing"
	"time"

	http "github.com/bogdanfinn/fhttp"
)

// names lists the cookies the jar would send to rawURL, sorted, because the
// order between cookies of different hosts does not survive a restore.
func names(j *Jar, rawURL string, now time.Time) []string {
	var out []string
	for _, c := range j.cookies(mustParseURL(rawURL), now) {
		out = append(out, c.Name)
	}
	sort.Strings(out)
	return out
}

func TestGetAllCookies(t *testing.T) {
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	jar := newTestJar()
	jar.setCookies(mustParseURL("https://a.example.com/login/form"), []*http.Cookie{
		{Name: "hostonly", Value: "1", Path: "/"},
		{Name: "shared", Value: "2", Path: "/", Domain: "example.com"},
		{Name: "admin", Value: "3", Path: "/admin", HttpOnly: true},
		{Name: "defaultpath", Value: "4"},
		{Name: "secure", Value: "5", Path: "/", Secure: true, SameSite: http.SameSiteStrictMode},
		{Name: "lasting", Value: "6", Path: "/", Expires: now.Add(2 * time.Hour)},
		{Name: "brief", Value: "7", Path: "/", MaxAge: 60},
	}, now)
	jar.setCookies(mustParseURL("http://127.0.0.1:8080/"), []*http.Cookie{{Name: "ip", Value: "8", Path: "/"}}, now)

	// One hour on, brief is gone.
	later := now.Add(time.Hour)
	got := jar.getAllCookies(later)
	want := map[string][]*http.Cookie{
		"a.example.com": {
			{Name: "hostonly", Value: "1", Path: "/"},
			{Name: "admin", Value: "3", Path: "/admin", HttpOnly: true},
			{Name: "defaultpath", Value: "4", Path: "/login"},
			{Name: "secure", Value: "5", Path: "/", Secure: true, SameSite: http.SameSiteStrictMode},
			{Name: "lasting", Value: "6", Path: "/", Expires: now.Add(2 * time.Hour)},
		},
		"example.com": {{Name: "shared", Value: "2", Path: "/", Domain: "example.com"}},
		"127.0.0.1":   {{Name: "ip", Value: "8", Path: "/"}},
	}
	if !reflect.DeepEqual(got, want) {
		for host, cookies := range got {
			t.Logf("%s: %v", host, cookies)
		}
		t.Fatal("GetAllCookies returned something else than what was set")
	}

	// A jar filled from the result sends the same cookies to every URL.
	restored := newTestJar()
	for host, cookies := range got {
		restored.setCookies(&url.URL{Scheme: "https", Host: host, Path: "/"}, cookies, later)
	}
	if again := restored.getAllCookies(later); !reflect.DeepEqual(again, want) {
		t.Errorf("the restored jar holds %v", again)
	}
	for _, at := range []time.Time{later, now.Add(3 * time.Hour)} {
		for _, u := range []string{
			"https://a.example.com/", "http://a.example.com/", "https://a.example.com/admin",
			"https://a.example.com/login/", "https://b.example.com/", "https://example.com/",
			"http://127.0.0.1/", "https://other.org/",
		} {
			if want, got := names(jar, u, at), names(restored, u, at); !reflect.DeepEqual(got, want) {
				t.Errorf("%s: the restored jar sends %v, the original %v", u, got, want)
			}
		}
	}
}

func TestGetAllCookiesReturnsCopies(t *testing.T) {
	jar := newTestJar()
	if all := jar.GetAllCookies(); all == nil || len(all) != 0 {
		t.Fatalf("an empty jar returned %v", all)
	}
	u := mustParseURL("https://example.com/")
	jar.SetCookies(u, []*http.Cookie{{Name: "a", Value: "1"}})
	jar.GetAllCookies()["example.com"][0].Value = "changed"
	if got := jar.Cookies(u)[0].Value; got != "1" {
		t.Errorf("changing the result changed the jar: %q", got)
	}
}
