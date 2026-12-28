package motore

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// Porta è una porta fisica dello switch.
type Porta struct {
	ID          string `json:"id"`
	Numero      int    `json:"numero"` // quello scritto sullo switch, se il nome non lo dice (Pro Max)
	Descrizione string `json:"descrizione"`
	Accesa      bool   `json:"accesa"`
	Velocita    string `json:"velocita"`
	Mezzo       string `json:"mezzo"`
	VLAN        int    `json:"vlan"`   // senza etichetta
	Tagged      []int  `json:"tagged"` // con etichetta
	Spenta      bool   `json:"spenta"` // disattivata dalla configurazione
	Gruppo      string `json:"gruppo"` // gruppo di porte di cui fa parte
}

// Gruppo è un'aggregazione di porte (LAG).
type Gruppo struct {
	ID     string   `json:"id"`
	Nome   string   `json:"nome"`
	Acceso bool     `json:"acceso"`
	Membri []string `json:"membri"`
}

// Sessione è il mirror che c'è adesso sullo switch.
type Sessione struct {
	Destinazione string   `json:"destinazione"`
	Sorgenti     []string `json:"sorgenti"`
	Attiva       bool     `json:"attiva"`
	Network      bool     `json:"network"`       // solo Enterprise
	UnaDirezione bool     `json:"una_direzione"` // solo Pro Max: qualche porta si copia solo in entrata o in uscita
}

// Stato è tutto ciò che si è letto dallo switch.
type Stato struct {
	Nome     string   `json:"nome"`
	Modello  string   `json:"modello"`
	Firmware string   `json:"firmware"`
	Dialetto Dialetto `json:"dialetto"`
	Porte    []*Porta `json:"porte"`
	Gruppi   []Gruppo `json:"gruppi"`
	Sessione Sessione `json:"sessione"`
	Vicini   []Vicino `json:"vicini"` // solo dopo LeggiVicini
	Fonti    []Fonte  `json:"fonti"`
}

func (s *Stato) ordina() {
	slices.SortFunc(s.Porte, func(a, b *Porta) int {
		x, y := chiavePorta(a.ID)
		z, k := chiavePorta(b.ID)
		if x != z {
			return x - z
		}
		return y - k
	})
}

func (s *Stato) porta(id string) *Porta {
	for _, p := range s.Porte {
		if p.ID == id {
			return p
		}
	}
	p := &Porta{ID: id, VLAN: 1}
	s.Porte = append(s.Porte, p)
	return p
}

func (s *Stato) esiste(id string) bool {
	return slices.ContainsFunc(s.Porte, func(p *Porta) bool { return p.ID == id }) ||
		slices.ContainsFunc(s.Gruppi, func(g Gruppo) bool { return g.ID == id })
}

func listaVLAN(s string) []int {
	var r []int
	for _, p := range strings.Split(s, ",") {
		a, b, lista := strings.Cut(strings.TrimSpace(p), "-")
		x, err := strconv.Atoi(a)
		if err != nil {
			continue
		}
		y := x
		if lista {
			if y, err = strconv.Atoi(b); err != nil || y > 4094 {
				continue
			}
		}
		for ; x <= y; x++ {
			r = append(r, x)
		}
	}
	return r
}

var (
	reVirgolette = regexp.MustCompile(`"([^"]+)"`)
	reIfEdge     = regexp.MustCompile(`^interface\s+(0/\d+)$`)
	reDescr      = regexp.MustCompile(`^description\s+['"]?(.*?)['"]?$`)
	reAddport    = regexp.MustCompile(`^addport\s+(3/\d+)`)
	reMonitor    = regexp.MustCompile(`^monitor session 1 (destination|source) interface (.+)$`)
	reStatoEdge  = regexp.MustCompile(`^(0/\d+)\s+(.*)\b(Up|Down)\b(.*)$`)
	reVelocita   = regexp.MustCompile(`^.*\b(\d+(?:\.\d+)?[GM]?) (?:Full|Half)\s+(\S+)`)
	reGruppo     = regexp.MustCompile(`^(\d+/\d+)\s+(\S+)\s+\d+\s+(Up|Down)\s+\S+\s+(?:Dynamic|Static)\s*(\S*)`)
	reIfEnt      = regexp.MustCompile(`(?i)^interface\s+((?:` + nomiLunghi + `)\d+)$`)
	reVLANEnt    = regexp.MustCompile(`^switchport general allowed vlan add (\S+)\s+(tagged|untagged)$`)
	rePvidEnt    = regexp.MustCompile(`^switchport (?:general |access )?pvid (\d+)$`)
	reStatoEnt   = regexp.MustCompile(`^((?:gi|tw|te)\d+)\s+(\S+)\s+(\S+)\s+(\S+)\s+\S+\s+\S+\s+(Up|Down)\b`)
	rePortaEnt   = regexp.MustCompile(`(?i)\b(?:gi|tw|te)\d+(?:-(?:gi|tw|te)?\d+)?\b`)
)

// leggiConfigEdge interpreta la running-config degli EdgeSwitch, sessione compresa.
func (s *Stato) leggiConfigEdge(testo string) {
	var p *Porta
	s.Sessione = Sessione{}
	for _, r := range strings.Split(testo, "\n") {
		r = strings.TrimSpace(r)
		switch {
		case strings.HasPrefix(r, "!System Description"):
			if m := reVirgolette.FindStringSubmatch(r); m != nil {
				s.Modello, _, _ = strings.Cut(m[1], ",")
			}
		case strings.HasPrefix(r, "!System Software Version"):
			if m := reVirgolette.FindStringSubmatch(r); m != nil {
				s.Firmware = m[1]
			}
		case strings.HasPrefix(r, "snmp-server sysname"):
			if m := reVirgolette.FindStringSubmatch(r); m != nil {
				s.Nome = m[1]
			}
		case strings.HasPrefix(r, "interface "):
			p = nil
			if m := reIfEdge.FindStringSubmatch(r); m != nil {
				p = s.porta(m[1])
			}
		case r == "exit":
			p = nil
		case r == "monitor session 1 mode":
			s.Sessione.Attiva = true
		case strings.HasPrefix(r, "monitor session 1 "):
			if m := reMonitor.FindStringSubmatch(r); m != nil && m[1] == "destination" {
				s.Sessione.Destinazione = nomeBreve(m[2])
			} else if m != nil {
				s.Sessione.Sorgenti = append(s.Sessione.Sorgenti, espandi(m[2])...)
			}
		case p == nil:
		case strings.HasPrefix(r, "description"):
			if m := reDescr.FindStringSubmatch(r); m != nil {
				p.Descrizione = strings.TrimSpace(m[1])
			}
		case strings.HasPrefix(r, "vlan pvid "):
			if n, err := strconv.Atoi(strings.TrimPrefix(r, "vlan pvid ")); err == nil {
				p.VLAN = n
			}
		case strings.HasPrefix(r, "vlan tagging "):
			p.Tagged = listaVLAN(strings.TrimPrefix(r, "vlan tagging "))
		case r == "shutdown":
			p.Spenta = true
		case strings.HasPrefix(r, "addport "):
			if m := reAddport.FindStringSubmatch(r); m != nil {
				p.Gruppo = m[1]
			}
		}
	}
	s.Sessione.Sorgenti = ordinate(s.Sessione.Sorgenti)
}

// velocita scrive allo stesso modo «1000», come fa il 48 PoE, e «1G».
func velocita(s string) string {
	n, err := strconv.Atoi(s)
	switch {
	case err != nil:
		return s
	case n >= 1000:
		return strconv.FormatFloat(float64(n)/1000, 'f', -1, 64) + "G"
	}
	return s + "M"
}

// leggiStatoEdge interpreta «show interfaces status all».
func (s *Stato) leggiStatoEdge(testo string) {
	for _, r := range strings.Split(testo, "\n") {
		m := reStatoEdge.FindStringSubmatch(strings.TrimSpace(r))
		if m == nil {
			continue
		}
		p := s.porta(m[1])
		p.Accesa = m[3] == "Up"
		if p.Descrizione == "" {
			p.Descrizione = strings.TrimSpace(m[2])
		}
		if v := reVelocita.FindStringSubmatch(m[4]); v != nil && p.Accesa {
			p.Velocita, p.Mezzo = velocita(v[1]), v[2]
		}
	}
}

// leggiGruppi interpreta «show port-channel brief». Restano solo i gruppi che hanno porte dentro.
func (s *Stato) leggiGruppi(testo string) {
	s.Gruppi = nil
	for _, r := range strings.Split(testo, "\n") {
		m := reGruppo.FindStringSubmatch(strings.TrimSpace(r))
		if m == nil {
			continue
		}
		g := Gruppo{ID: m[1], Nome: m[2], Acceso: m[3] == "Up", Membri: espandi(m[4])}
		for _, x := range g.Membri {
			if s.esiste(x) {
				s.porta(x).Gruppo = g.ID
			}
		}
		s.Gruppi = append(s.Gruppi, g)
	}
}

// leggiConfigEnterprise interpreta la running-config Enterprise, che non contiene la sessione.
func (s *Stato) leggiConfigEnterprise(testo string) {
	var p *Porta
	for _, r := range strings.Split(testo, "\n") {
		r = strings.TrimSpace(r)
		if m := reIfEnt.FindStringSubmatch(r); m != nil {
			p = s.porta(nomeBreve(m[1]))
			continue
		}
		switch {
		case strings.HasPrefix(r, "interface ") || r == "!":
			p = nil
		case strings.HasPrefix(r, "hostname "):
			s.Nome = strings.Trim(strings.TrimPrefix(r, "hostname "), `" `)
		case p == nil:
		case strings.HasPrefix(r, "description "):
			p.Descrizione = strings.Trim(strings.TrimPrefix(r, "description "), `" `)
		case r == "shutdown":
			p.Spenta = true
		default:
			if m := reVLANEnt.FindStringSubmatch(r); m != nil {
				if v := listaVLAN(m[1]); m[2] == "tagged" {
					p.Tagged = append(p.Tagged, v...)
				} else if len(v) > 0 {
					p.VLAN = v[0]
				}
			} else if m := rePvidEnt.FindStringSubmatch(r); m != nil {
				p.VLAN, _ = strconv.Atoi(m[1])
			}
		}
	}
}

// leggiStatoEnterprise interpreta «show interface status».
func (s *Stato) leggiStatoEnterprise(testo string) {
	for _, r := range strings.Split(testo, "\n") {
		m := reStatoEnt.FindStringSubmatch(strings.TrimSpace(r))
		if m == nil {
			continue
		}
		p := s.porta(m[1])
		p.Mezzo, p.Accesa = m[2], m[5] == "Up"
		if _, err := strconv.Atoi(m[4]); err == nil && p.Accesa {
			p.Velocita = velocita(m[4])
		}
	}
}

// leggiSessioneEnterprise interpreta «show monitor session 1»:
//
//	Destination: tw8, network port
//	Source: port te2, both
func (s *Stato) leggiSessioneEnterprise(testo string) {
	s.Sessione = Sessione{}
	for _, r := range strings.Split(testo, "\n") {
		k, v, _ := strings.Cut(strings.ToLower(strings.TrimSpace(r)), ":")
		switch k {
		case "destination":
			s.Sessione.Destinazione = rePortaEnt.FindString(v)
			s.Sessione.Network = strings.Contains(v, "network")
		case "source":
			for _, x := range rePortaEnt.FindAllString(v, -1) {
				s.Sessione.Sorgenti = append(s.Sessione.Sorgenti, espandi(x)...)
			}
		}
	}
	s.Sessione.Sorgenti = ordinate(s.Sessione.Sorgenti)
	s.Sessione.Attiva = s.Sessione.Destinazione != "" && len(s.Sessione.Sorgenti) > 0
}
