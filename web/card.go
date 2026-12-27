package main

import (
	"fmt"
	"math/rand"
	"strings"
	"sync/atomic"
	"time"
)

const assetBase = "https://raw.githubusercontent.com/rar-file/claude-rpc/main/site/img/clawd/clawd-"

var statusAssets = map[string]string{
	"working":      "working-building",
	"thinking":     "working-typing",
	"idle":         "sleeping",
	"notification": "notification",
}

var files = []struct{ name, lang string }{
	{"daemon.js", "JavaScript"}, {"format.js", "JavaScript"}, {"presence.js", "JavaScript"},
	{"README.md", "Markdown"}, {"config.example.json", "JSON"},
}
var tools = []string{"Read", "Edit", "Bash", "Grep", "Write"}

var private atomic.Bool
var forced atomic.Int32

var states = []string{"", "working", "thinking", "idle", "notification"}
var stateNames = []string{"自動", "Working", "Thinking", "Idle", "Waiting"}

type session struct {
	status              string
	tool, file, lang    string
	since, until, began time.Time
	tokens              float64
	prompts             int
	added               int

	last  string
	index int
	at    time.Time
}

func newSession(tokens float64) *session {
	return &session{tokens: tokens, began: time.Now()}
}

func (s *session) step(now time.Time) {
	if fixed := states[forced.Load()]; fixed != "" {
		if s.status != fixed {
			s.status, s.tool, s.until = fixed, "", time.Time{}
		}
	} else if now.After(s.until) {
		next, lo, hi := "thinking", 8, 30
		switch s.status {
		case "thinking":
			next, lo, hi = "working", 40, 150
		case "working":
			if rand.Intn(4) == 0 {
				next, lo, hi = "notification", 10, 20
			} else {
				next, lo, hi = "idle", 40, 120
			}
		case "notification":
			next, lo, hi = "working", 30, 90
		}
		if next == "thinking" {
			s.prompts++
		}
		s.status = next
		s.until = now.Add(time.Duration(lo+rand.Intn(hi-lo)) * time.Second)
		s.tool = ""
	}

	switch s.status {
	case "thinking":
		s.tokens += float64(500 + rand.Intn(4000))
	case "working":
		s.tokens += float64(2000 + rand.Intn(15000))
		if s.tool == "" || rand.Intn(3) == 0 {
			f := files[rand.Intn(len(files))]
			s.tool, s.file, s.lang = tools[rand.Intn(len(tools))], f.name, f.lang
			s.since = now
		}
		if s.tool == "Edit" || s.tool == "Write" {
			s.added += rand.Intn(20)
		}
	}
}

func fmtNum(n float64) string {
	if n < 1000 {
		return fmt.Sprintf("%.0f", n)
	}
	if n < 999950 {
		return fmt.Sprintf("%.1fk", n/1e3)
	}
	if n < 999995000 {
		return fmt.Sprintf("%.2fM", n/1e6)
	}
	return fmt.Sprintf("%.2fB", n/1e9)
}

func toolElapsed(d time.Duration) string {
	sec := int(d.Seconds())
	switch {
	case sec < 60:
		return fmt.Sprintf("%ds", sec)
	case sec < 600:
		return fmt.Sprintf("%.1fmin", float64(sec)/60)
	}
	return fmt.Sprintf("%dmin", sec/60)
}

func join(parts ...string) string {
	var out []string
	for _, p := range parts {
		if p != "" {
			out = append(out, p)
		}
	}
	return strings.Join(out, " · ")
}

func (s *session) activity(c map[string]string, start time.Time) map[string]any {
	now := time.Now()
	s.step(now)

	project := strings.TrimSpace(c["project"])
	if project == "" {
		project = "project"
	}
	if r := []rune(project); len(r) > 60 {
		project = string(r[:60])
	}
	model := strings.TrimSpace(c["model"] + " " + c["effort"])
	tokens := fmtNum(s.tokens) + " tokens"
	prompts := fmt.Sprintf("%d prompts", s.prompts)
	if s.prompts == 1 {
		prompts = "1 prompt"
	}

	var frames [][2]string
	var largeText, verbose string
	switch s.status {
	case "working":
		frames = [][2]string{{"Working in " + project, join(s.tool, s.file, toolElapsed(now.Sub(s.since)), tokens)}}
		largeText, verbose = "Working on a "+s.lang+" file", "Using "+s.tool
	case "thinking":
		frames = [][2]string{{"Thinking in " + project, join(model, prompts, tokens)}}
		largeText, verbose = "Reasoning with "+model, "Thinking"
	case "notification":
		frames = [][2]string{{"Waiting on you · " + project, join(model, prompts)}}
		largeText, verbose = "Permission needed", "Waiting on you"
	default:
		today := fmt.Sprintf("%.1fh today", now.Sub(s.began).Hours())
		frames = [][2]string{
			{"Idle in " + project, join(model, today)},
			{"Lifetime · " + tokens, prompts},
		}
		if s.added > 0 {
			frames = append(frames, [2]string{fmt.Sprintf("Code churn · %d added", s.added), "JavaScript"})
		}
		largeText, verbose = "Idle · "+model, "Standing by"
	}

	if s.status != s.last {
		s.last, s.index, s.at = s.status, 0, now
	} else if len(frames) > 1 && now.Sub(s.at) >= 12*time.Second {
		s.index, s.at = s.index+1, now
	}
	f := frames[s.index%len(frames)]

	hide := private.Load()
	if hide {
		switch s.status {
		case "working":
			f = [2]string{"Working in a private project", join(model, tokens)}
			largeText = "Working"
			verbose = "Working"
		case "thinking":
			f = [2]string{"Thinking", join(model, tokens)}
		case "notification":
			f = [2]string{"Waiting on you", model}
		default:
			f = [2]string{"Idle", model}
		}
	}

	img := c["image"]
	if img == "" {
		img = assetBase + statusAssets[s.status] + ".gif"
	}
	assets := map[string]any{"large_image": img, "large_text": largeText}
	if s.status != "notification" {
		assets["small_image"] = s.status
		assets["small_text"] = verbose
	}

	var btns []map[string]string
	if strings.HasPrefix(c["github"], "https://") {
		btns = append(btns, map[string]string{"label": "View on GitHub →", "url": c["github"]})
	}
	btns = append(btns, map[string]string{"label": "Get claude-rpc →", "url": "https://claude-rpc.com/get?ref=discord"})

	act := map[string]any{
		"name":       "Claude Code",
		"type":       0,
		"details":    f[0],
		"state":      f[1],
		"timestamps": map[string]any{"start": start.UnixMilli()},
		"assets":     assets,
	}
	if !hide {
		act["buttons"] = btns
	}
	return act
}
