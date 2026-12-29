package app

import (
	"database/sql"
	"encoding/json"
	"errors"
	"strings"

	"taf-server/internal/arena"
	"taf-server/internal/pvp"

	http "github.com/dobyte/due/component/http/v2"
)

func (a *api) registerArena(v1 http.Router) error {
	// Lessons use the same combat engine and orders as live duels.
	// Their opponents and starting positions come from the lesson tables.
	tables, err := arena.Load(a.pvp)
	if err != nil {
		return err
	}
	for _, op := range []string{"profile", "save", "create", "join", "order", "leave",
		"again", "adjust", "drill", "drillOrder", "drillNext", "drillRetry", "drillReset", "match", "cancel", "record"} {
		v1.Post("/pvp/"+op, a.handle(true, a.duelRoute(op, tables)))
	}
	return nil
}

// All commands share the original PVP receipt namespace. On an old receipt
// project the current state, even if the player has since entered a real room.
func (p *pvpTx) command(op string, in pvpInput, tables *arena.Tables) (object, error) {
	data := object{}
	if p.room == nil {
		if err := p.loadQueue(p.uid, &p.queue); err != nil {
			return nil, err
		}
		if p.queue != nil && p.queue.expired() {
			if err := p.dequeue(); err != nil {
				return nil, err
			}
			data["queueExpired"] = true
		}
	}
	read := op == "profile" || op == "record"
	var retry bool
	var err error
	if !read {
		retry, err = p.receipt(op, in)
		if err != nil {
			return nil, err
		}
	}
	drill := strings.HasPrefix(op, "drill")
	if !retry {
		switch {
		case op == "again" || op == "adjust":
			err = p.runback(op, in)
		case op == "cancel":
			if p.queue == nil || p.queue.ID != in.ID {
				return nil, duelStale
			}
			if err = p.dequeue(); err != nil {
				return nil, err
			}
		case op == "profile":
			if p.queue != nil {
				err = p.pair()
			}
		case p.queue != nil:
			return nil, problem{409, "正在快配，请先取消排队"}
		case drill || op == "match" || op == "record":
			if p.room != nil {
				return nil, duelStale
			}
			if op == "match" {
				err = p.enqueue(tables.Match)
			}
		default:
			err = p.apply(op, in)
		}
		if err != nil {
			return nil, err
		}
	}
	data["formation"] = p.formation
	p.showRoster(data)
	rules := p.rules
	if p.room == nil && p.queue == nil {
		switch {
		case drill:
			d, err := p.practice(op, in, tables, retry)
			if err != nil {
				return nil, err
			}
			rules = d.Drill.Rules
			data["drill"] = struct {
				ID  string `json:"id"`
				Rev int    `json:"rev"`
				arena.View
			}{d.ID, d.Rev, d.Drill.View()}
		default:
			if err := p.lobby(data, tables); err != nil {
				return nil, err
			}
			if op == "record" {
				id, ok := data["recordId"].(string)
				if !ok {
					return nil, duelNotFound
				}
				m, err := p.lockRoom(id)
				if err != nil {
					return nil, err
				}
				if m == nil || m.side(p.uid) < 0 || m.phase() != "done" || len(m.Battle.Rounds) == 0 {
					return nil, duelNotFound
				}
				view := m.view(p.uid)
				delete(view, "again")
				data["room"], data["archive"], rules = view, true, m.Rules
			}
		}
	} else if p.room != nil {
		data["room"], rules = p.room.view(p.uid), p.room.Rules
	} else {
		data["queue"] = p.queue.view()
	}
	data["rules"] = rules.Public()
	return data, nil
}

type drillState struct {
	ID    string
	Rev   int
	Drill *arena.Drill
}

func (p *pvpTx) practice(op string, in pvpInput, tables *arena.Tables, retry bool) (*drillState, error) {
	var d drillState
	var raw []byte
	err := p.QueryRowContext(p, "SELECT id,rev,UNCOMPRESS(snapshot) FROM arena_drills WHERE uid=?", p.uid).Scan(&d.ID, &d.Rev, &raw)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	if !retry && op != "drill" && (d.ID == "" || d.ID != in.ID || d.Rev != in.Rev) {
		return nil, duelStale
	}
	if !retry && (op == "drillReset" || d.ID == "" && op == "drill") {
		d.ID, d.Rev = randomHex(16), 0
		d.Drill, err = tables.Start()
		if err != nil {
			return nil, err
		}
	} else {
		incompatible := problem{422, "演练存档不兼容，可重新开始演练"}
		if json.Unmarshal(raw, &d.Drill) != nil || d.Drill == nil {
			return nil, incompatible
		}
		if d.Drill.Version == 1 {
			// Never apply an old command to a different set of orders. Re-enter
			// (or replay a receipt) to migrate once, without weekly credit.
			d.Drill, err = tables.Upgrade(d.Drill)
			if err != nil {
				return nil, incompatible
			}
			if !retry && op != "drill" {
				return nil, duelStale
			}
			return p.saveDrill(&d)
		}
		if d.Drill.Validate() != nil {
			return nil, incompatible
		}
		if retry || op == "drill" {
			return &d, nil
		}
		switch op {
		case "drillOrder":
			if in.Skill == nil {
				return nil, invalid
			}
			err = d.Drill.Order(pvp.Order{Skill: *in.Skill, Target: *in.Target})
			if err == nil && d.Drill.Previous == nil {
				err = p.api.countWeekly(p.request, p.Tx, "arena")
			}
		case "drillNext":
			err = d.Drill.Next()
		case "drillRetry":
			err = d.Drill.Retry()
		default:
			return nil, invalid
		}
		if errors.Is(err, arena.ErrPhase) {
			return nil, duelStale
		}
		if errors.Is(err, arena.ErrOrder) {
			return nil, problem{400, "本段灵令或目标无效"}
		}
		if err != nil {
			return nil, err
		}
	}
	return p.saveDrill(&d)
}

func (p *pvpTx) saveDrill(d *drillState) (*drillState, error) {
	raw, err := json.Marshal(d.Drill)
	if err != nil {
		return nil, err
	}
	d.Rev++
	_, err = p.ExecContext(p, `INSERT INTO arena_drills(uid,id,rev,snapshot) VALUES(?,?,?,COMPRESS(?)) AS new
        ON DUPLICATE KEY UPDATE id=new.id,rev=new.rev,snapshot=new.snapshot`, p.uid, d.ID, d.Rev, raw)
	return d, err
}
