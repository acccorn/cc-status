package main

import (
	"bufio"
	"crypto/rand"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

var conf = map[string]string{"id": "1506443909406920948", "model": "Opus 5.6", "effort": "Extra", "token": "2.7M", "hours": "55", "project": "claude-rpc", "github": "https://github.com/rar-file/claude-rpc", "image": ""}

var (
	mu         sync.Mutex
	statusText = "停止中"
	current    map[string]any
	seen       = time.Now()
	cmd        = make(chan map[string]string, 8)
	change     = make(chan map[string]string, 8)
)

func setStatus(s string) {
	mu.Lock()
	statusText = s
	mu.Unlock()
}

func confPath() string {
	exe, _ := os.Executable()
	return filepath.Join(filepath.Dir(exe), "config.txt")
}

func load() {
	f, err := os.Open(confPath())
	if err != nil {
		return
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		if k, v, ok := strings.Cut(sc.Text(), "="); ok {
			conf[strings.Trim(k, "\ufeff ")] = strings.TrimSpace(v)
		}
	}
	if m, ok := strings.CutSuffix(conf["model"], " "+conf["effort"]); ok {
		conf["model"] = m
	}
}

func parseTokens(s string) float64 {
	s = strings.ToUpper(strings.TrimSpace(s))
	mul := 1.0
	if v, ok := strings.CutSuffix(s, "M"); ok {
		s, mul = v, 1e6
	} else if v, ok := strings.CutSuffix(s, "K"); ok {
		s, mul = v, 1e3
	}
	n, _ := strconv.ParseFloat(s, 64)
	return n * mul
}

func send(p io.ReadWriter, op uint32, v any) error {
	done := make(chan error, 1)
	go func() { done <- exchange(p, op, v) }()
	select {
	case err := <-done:
		return err
	case <-time.After(5 * time.Second):
		return fmt.Errorf("timeout")
	}
}

func exchange(p io.ReadWriter, op uint32, v any) error {
	body, _ := json.Marshal(v)
	buf := make([]byte, 8, 8+len(body))
	binary.LittleEndian.PutUint32(buf, op)
	binary.LittleEndian.PutUint32(buf[4:], uint32(len(body)))
	if _, err := p.Write(append(buf, body...)); err != nil {
		return err
	}

	head := make([]byte, 8)
	if _, err := io.ReadFull(p, head); err != nil {
		return err
	}
	res := make([]byte, binary.LittleEndian.Uint32(head[4:]))
	if _, err := io.ReadFull(p, res); err != nil {
		return err
	}
	if binary.LittleEndian.Uint32(head) == 2 || strings.Contains(string(res), `"evt":"ERROR"`) {
		return fmt.Errorf("%s", res)
	}
	return nil
}

func connect(id string) (*os.File, error) {
	var err error
	for i := 0; i < 10; i++ {
		var f *os.File
		f, err = os.OpenFile(`\\.\pipe\discord-ipc-`+strconv.Itoa(i), os.O_RDWR, 0)
		if err != nil {
			continue
		}
		if err = send(f, 0, map[string]any{"v": 1, "client_id": id}); err == nil {
			return f, nil
		}
		f.Close()
	}
	return nil, err
}

func worker() {
	var cur map[string]string
	var pipe *os.File
	var start time.Time
	var sess *session
	tick := time.NewTicker(5 * time.Second)

	drop := func() {
		if pipe != nil {
			pipe.Close()
			pipe = nil
		}
	}

	update := func() {
		if cur == nil {
			return
		}
		if pipe == nil {
			p, err := connect(cur["id"])
			if err != nil {
				setStatus("Discordに接続できません")
				return
			}
			pipe = p
		}
		act := sess.activity(cur, start)
		mu.Lock()
		current = act
		mu.Unlock()
		err := send(pipe, 1, map[string]any{
			"cmd":   "SET_ACTIVITY",
			"nonce": strconv.FormatInt(time.Now().UnixNano(), 10),
			"args": map[string]any{
				"pid":      os.Getpid(),
				"activity": act,
			},
		})
		if err != nil {
			drop()
			setStatus("エラー: IDを確認してください")
			return
		}
		setStatus("表示中")
	}

	for {
		select {
		case m := <-change:
			if cur != nil {
				for k, v := range m {
					cur[k] = v
				}
			}
		case c := <-cmd:
			drop()
			cur = c
			if c == nil {
				setStatus("停止中")
				continue
			}
			h, _ := strconv.Atoi(c["hours"])
			start = time.Now().Add(-time.Duration(h) * time.Hour)
			sess = newSession(parseTokens(c["token"]))
			update()
		case <-tick.C:
			update()
		}
	}
}

func save() {
	out := ""
	for k, v := range conf {
		out += k + "=" + v + "\r\n"
	}
	os.WriteFile(confPath(), []byte(out), 0644)
}

func snapshot() map[string]string {
	m := map[string]string{}
	for k, v := range conf {
		m[k] = v
	}
	return m
}

func apply(key, val string) {
	mu.Lock()
	defer mu.Unlock()
	val = strings.ReplaceAll(strings.ReplaceAll(val, "\r", ""), "\n", "")
	switch key {
	case "model", "effort", "project":
		conf[key] = val
		select {
		case change <- map[string]string{key: val}:
		default:
		}
	case "image", "github":
		conf[key] = val
		select {
		case change <- map[string]string{key: val}:
		default:
		}
	case "id", "token", "hours":
		conf[key] = val
		if current != nil {
			cmd <- snapshot()
		}
	case "status":
		for i, s := range states {
			if s == val {
				forced.Store(int32(i))
				conf[key] = val
			}
		}
	case "private":
		private.Store(val == "true")
		conf[key] = val
	case "start":
		cmd <- snapshot()
	case "stop":
		current = nil
		cmd <- nil
		return
	}
	save()
}

func handler(token string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.Host, "127.0.0.1:") || r.URL.Query().Get("t") != token {
			http.NotFound(w, r)
			return
		}
		if r.URL.Path == "/set" && r.Method == http.MethodPost {
			apply(r.URL.Query().Get("k"), r.URL.Query().Get("v"))
		}
		mu.Lock()
		defer mu.Unlock()
		seen = time.Now()
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{"conf": conf, "status": statusText, "card": current})
	})
}

func main() {
	load()
	private.Store(conf["private"] == "true")
	for i, s := range states {
		if s == conf["status"] {
			forced.Store(int32(i))
		}
	}

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return
	}
	b := make([]byte, 16)
	rand.Read(b)
	token := hex.EncodeToString(b)
	url := "http://" + ln.Addr().String() + "/?t=" + token

	go worker()
	apply("start", "")
	go http.Serve(ln, handler(token))
	fmt.Println(url)

	for {
		time.Sleep(5 * time.Second)
		mu.Lock()
		idle := time.Since(seen)
		mu.Unlock()
		if idle > 3*time.Minute {
			return
		}
	}
}
