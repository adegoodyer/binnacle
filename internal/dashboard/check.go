package dashboard

import (
	"net/url"
	"path"
	"strings"
)

// URL is the entry's main link for env ("" for an entry with no envs), or "" when the entry has no such environment.
func (e Entry) URL(env string) string {
	if len(e.Rows) == 0 {
		return ""
	}
	return e.Rows[0].URLs[env]
}

// CheckTarget is the URL whose answer gives the entry's status in env, or "" when it isn't checked: an explicit
// check: (with {env} filled in) when it has one, otherwise its main link when the link's host matches one of
// check.hosts. check: false turns it off, and an environment the entry doesn't have is never checked.
func (d *Dashboard) CheckTarget(e Entry, env string) string {
	if e.NoCheck || e.URL(env) == "" {
		return ""
	}
	if e.Check != "" {
		return e.CheckURL(env)
	}
	raw := e.URL(env)
	u, err := url.Parse(raw)
	if raw == "" || err != nil {
		return ""
	}
	host := strings.ToLower(u.Hostname())
	for _, glob := range d.Check.Hosts {
		if ok, _ := path.Match(strings.ToLower(glob), host); ok {
			return raw
		}
	}
	return ""
}
