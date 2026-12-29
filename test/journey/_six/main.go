// This local-only target builds through six.py with the same Go overlay and
// Luban tables as the six-field balance run. It has no storage or live routes.
package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"time"

	"taf-server/internal/pvp"
)

type server struct {
	rules  *pvp.Rules
	config []byte
}
type match struct {
	Version  string          `json:"version"`
	Teams    []pvp.Formation `json:"teams"`
	Priority int             `json:"priority"`
}
type state struct {
	ID     int `json:"id"`
	HP     int `json:"hp"`
	Rage   int `json:"rage"`
	Shield int `json:"shield"`
	Meter  int `json:"meter"`
}
type action struct {
	pvp.RosterFrame
	After []state `json:"after"`
}
type replay struct {
	Version string     `json:"version"`
	Units   []pvp.Unit `json:"units"`
	Actions []action   `json:"actions"`
	Final   []state    `json:"final"`
	Winner  int        `json:"winner"`
	Reason  string     `json:"reason"`
}

func snapshot(b *pvp.Battle) []state {
	out := make([]state, len(b.Units))
	for i, u := range b.Units {
		out[i] = state{u.ID, u.HP, u.Rage, u.Shield, u.Meter}
	}
	return out
}
func load(dir string) (*server, error) {
	base, err := pvp.Load()
	if err != nil {
		return nil, err
	}
	r, err := pvp.RosterRules(base, dir)
	if err != nil {
		return nil, err
	}
	r.Lab.Duel, r.Lab.SplitTies = true, true
	names := map[int]string{}
	for _, id := range r.Default.Team {
		names[id] = r.Heroes[id].Name
	}
	cfg := map[string]any{"default": r.Default, "numbers": r.Numbers, "guardSeat": r.GuardSeat, "rageMax": r.RageMax, "roundLimit": r.RoundLimit, "names": names}
	for _, key := range []string{"channel", "medium", "field", "spread"} {
		data, err := os.ReadFile(filepath.Join(dir, "tb"+key+".json"))
		if err != nil {
			return nil, err
		}
		cfg[key] = json.RawMessage(data)
	}
	data, err := json.Marshal(cfg)
	return &server{rules: r, config: data}, err
}

var errTeam = errors.New("invalid five-hero formation")

func (s *server) fight(req match) (replay, error) {
	// Observer and signed positions belong to one request, including mirror matches.
	r := *s.rules
	lab := *r.Lab
	r.Lab = &lab
	if len(req.Teams) != 2 {
		return replay{}, errTeam
	}
	for _, f := range req.Teams {
		for _, id := range f.Team {
			if _, ok := lab.Fields[id]; !ok && !slices.Contains(r.Default.Team, id) {
				return replay{}, errTeam
			}
		}
	}
	b, err := r.Start([2]pvp.Formation(req.Teams), req.Priority)
	if err != nil {
		return replay{}, errTeam
	}
	out := replay{Version: lab.Rule.Version, Units: slices.Clone(b.Units)}
	lab.Observe = func(frame pvp.RosterFrame) {
		out.Actions = append(out.Actions, action{frame, snapshot(&b)})
	}
	for b.Reason == "pending" {
		if len(b.Rounds) >= r.RoundLimit {
			return replay{}, errors.New("round limit exceeded")
		}
		if err := r.Resolve(&b, [2]pvp.Order{}, [2]bool{}, [32]byte{}); err != nil {
			return replay{}, err
		}
	}
	out.Winner, out.Reason, out.Final = b.Winner, b.Reason, snapshot(&b)
	return out, nil
}
func (s *server) handler(web string) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/config", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write(s.config)
	})
	mux.HandleFunc("POST /api/fight", func(w http.ResponseWriter, r *http.Request) {
		data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 4096))
		var q match
		d := json.NewDecoder(bytes.NewReader(data))
		d.DisallowUnknownFields()
		if err != nil || d.Decode(&q) != nil || d.Decode(new(any)) != io.EOF {
			http.Error(w, "invalid request", 400)
			return
		}
		if q.Version != s.rules.Lab.Rule.Version {
			http.Error(w, "rule version changed", 409)
			return
		}
		report, err := s.fight(q)
		if errors.Is(err, errTeam) {
			http.Error(w, err.Error(), 400)
			return
		}
		if err != nil {
			log.Print(err)
			http.Error(w, "simulation failed", 500)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(report)
	})
	if web != "" {
		mux.Handle("GET /", http.FileServer(http.Dir(web)))
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		mux.ServeHTTP(w, r)
	})
}
func main() {
	dir := flag.String("tables", "", "Luban output")
	web := flag.String("web", "", "compiled viewer")
	port := flag.Int("port", 0, "loopback port")
	flag.Parse()
	app, err := load(*dir)
	if err != nil {
		log.Fatal(err)
	}
	listener, err := net.Listen("tcp4", fmt.Sprintf("127.0.0.1:%d", *port))
	if err != nil {
		log.Fatal(err)
	}
	fmt.Printf("http://%s\n", listener.Addr())
	log.Fatal((&http.Server{Handler: app.handler(*web), ReadHeaderTimeout: 4 * time.Second, ReadTimeout: 10 * time.Second, WriteTimeout: 30 * time.Second}).Serve(listener))
}
