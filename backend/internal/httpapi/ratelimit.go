package httpapi

import (
	"net"
	"net/http"
	"sync"

	"golang.org/x/time/rate"
)

// ipLimiter limits requests per client IP (RemoteAddr; proxy headers are not trusted).
// shortcut: in-memory and per-process, entries pruned only past 10k IPs; use a shared store if the API scales out.
type ipLimiter struct {
	mu  sync.Mutex
	rpm int
	m   map[string]*rate.Limiter
}

func newIPLimiter(rpm int) *ipLimiter { return &ipLimiter{rpm: rpm, m: map[string]*rate.Limiter{}} }

func (l *ipLimiter) allow(r *http.Request) bool {
	ip, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		ip = r.RemoteAddr
	}
	return l.allowKey(ip)
}

// allowKey limits by any string key (a client IP or a user id); rpm <= 0 means unlimited.
func (l *ipLimiter) allowKey(ip string) bool {
	if l.rpm <= 0 {
		return true
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	lim, ok := l.m[ip]
	if !ok {
		if len(l.m) > 10000 {
			l.m = map[string]*rate.Limiter{}
		}
		lim = rate.NewLimiter(rate.Limit(float64(l.rpm)/60), l.rpm)
		l.m[ip] = lim
	}
	return lim.Allow()
}
