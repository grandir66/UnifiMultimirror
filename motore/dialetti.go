// Package motore legge e imposta il mirror di più porte sugli switch UniFi, via SSH.
package motore

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
)

// Dialetto è il modo di parlare della riga di comando dello switch.
type Dialetto string

const (
	// EdgeSwitch: aggregator e simili. Porte «0/3», gruppi «3/1», la sessione si vede nella running-config.
	EdgeSwitch Dialetto = "edgeswitch"
	// Enterprise: USW Enterprise, comandi di tipo Cisco. Porte «tw8» e «te2», la sessione si legge solo
	// con «show monitor session 1».
	// Trappola (20/11/2026): qui «comando ?» più Invio esegue il comando. Il programma non usa mai «?».
	Enterprise Dialetto = "enterprise"
	// ProMax: USW Pro Max, porte «gi1», «tw3» e «te1». Vedi promax.go.
	ProMax Dialetto = "promax"
)

// prefissi delle porte Enterprise, nell'ordine in cui si mostrano.
var prefissi = []struct{ breve, lungo string }{
	{"gi", "GigabitEthernet"}, {"tw", "TwoPointFiveGigabitEthernet"}, {"te", "TenGigabitEthernet"},
}

const nomiLunghi = `TwoPointFiveGigabitEthernet|TenGigabitEthernet|GigabitEthernet`

var (
	reEnterprise = regexp.MustCompile(`(?im)^interface\s+(?:` + nomiLunghi + `)\d+`)
	reLungo      = regexp.MustCompile(`(?i)^(` + nomiLunghi + `)(\d+)$`)
	reBreve      = regexp.MustCompile(`(?i)^(gi|tw|te)(\d+)$`)
	reNumerica   = regexp.MustCompile(`^(\d+)/(\d+)$`)
	reLag        = regexp.MustCompile(`(?i)^lag\s*(\d+)$`)
	reIntervallo = regexp.MustCompile(`(?i)^(gi|tw|te|\d+/)(\d+)-(gi|tw|te|\d+/)?(\d+)$`)
)

func rileva(runningConfig string) Dialetto {
	if reEnterprise.MatchString(runningConfig) {
		return Enterprise
	}
	if reProMax.MatchString(runningConfig) {
		return ProMax
	}
	return EdgeSwitch
}

// nomeBreve porta un nome di porta alla forma che usa il programma: «tw8», «0/3», «3/1».
func nomeBreve(s string) string {
	s = strings.TrimSpace(s)
	if m := reLungo.FindStringSubmatch(s); m != nil {
		for _, p := range prefissi {
			if strings.EqualFold(p.lungo, m[1]) {
				return p.breve + m[2]
			}
		}
	}
	if m := reLag.FindStringSubmatch(s); m != nil {
		return "3/" + m[1]
	}
	if reBreve.MatchString(s) {
		return strings.ToLower(s)
	}
	return s
}

// nomeCLI è il nome da scrivere nei comandi: «tw8» diventa «TwoPointFiveGigabitEthernet8».
func nomeCLI(porta string) string {
	if m := reBreve.FindStringSubmatch(porta); m != nil {
		for _, p := range prefissi {
			if strings.EqualFold(p.breve, m[1]) {
				return p.lungo + m[2]
			}
		}
	}
	return porta
}

func portaValida(s string) bool { return reNumerica.MatchString(s) || reBreve.MatchString(s) }

// espandi trasforma «0/8-0/9», «0/8-9», «tw1-3» ed elenchi con la virgola in porte singole. Quello che non
// riconosce resta com'è, così la verifica lo mostra invece di nasconderlo.
func espandi(s string) []string {
	var r []string
	for _, p := range strings.Split(s, ",") {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		m := reIntervallo.FindStringSubmatch(strings.ReplaceAll(p, " ", ""))
		if m == nil || m[3] != "" && !strings.EqualFold(m[1], m[3]) {
			r = append(r, nomeBreve(p))
			continue
		}
		da, _ := strconv.Atoi(m[2])
		a, _ := strconv.Atoi(m[4])
		if a < da || a-da > 128 {
			r = append(r, p)
			continue
		}
		for n := da; n <= a; n++ {
			r = append(r, strings.ToLower(m[1])+strconv.Itoa(n))
		}
	}
	return r
}

func chiavePorta(p string) (int, int) {
	if m := reNumerica.FindStringSubmatch(p); m != nil {
		a, _ := strconv.Atoi(m[1])
		b, _ := strconv.Atoi(m[2])
		return a, b
	}
	if m := reBreve.FindStringSubmatch(p); m != nil {
		n, _ := strconv.Atoi(m[2])
		for i, x := range prefissi {
			if strings.EqualFold(x.breve, m[1]) {
				return 100 + i, n
			}
		}
	}
	return 999, 0
}

// ordinate toglie i doppioni e mette le porte nell'ordine in cui stanno sullo switch.
func ordinate(p []string) []string {
	r := slices.Clone(p)
	sort.Slice(r, func(i, j int) bool {
		a, b := chiavePorta(r[i])
		c, d := chiavePorta(r[j])
		if a != c {
			return a < c
		}
		if b != d {
			return b < d
		}
		return r[i] < r[j]
	})
	return slices.Compact(r)
}

// Mirror è la configurazione voluta: da quali porte si copia e verso quale.
type Mirror struct {
	Destinazione string   `json:"destinazione"`
	Sorgenti     []string `json:"sorgenti"`
}

// Comandi prepara le righe da scrivere dentro «configure» per arrivare a m partendo dallo stato letto.
func Comandi(s *Stato, m Mirror) ([]string, error) {
	sorgenti := ordinate(m.Sorgenti)
	if m.Destinazione == "" {
		return nil, errors.New("manca la porta di destinazione")
	}
	if len(sorgenti) == 0 {
		return nil, errors.New("manca almeno una porta sorgente")
	}
	for _, p := range append([]string{m.Destinazione}, sorgenti...) {
		if !portaValida(p) || !s.esiste(p) {
			return nil, fmt.Errorf("la porta %q non esiste su questo switch", p)
		}
	}
	if slices.Contains(sorgenti, m.Destinazione) {
		return nil, fmt.Errorf("la porta %s non può essere sorgente e destinazione insieme", m.Destinazione)
	}
	if s.Dialetto == ProMax {
		return comandiProMax(s, m.Destinazione, sorgenti)
	}
	var c []string
	if s.Dialetto == Enterprise {
		// Qui non esiste «no monitor session 1» da solo: si toglie ciò che non serve più, pezzo per pezzo.
		for _, v := range s.Sessione.Sorgenti {
			if !slices.Contains(sorgenti, v) {
				c = append(c, "no monitor session 1 source interface "+nomeCLI(v))
			}
		}
		if d := s.Sessione.Destinazione; d != "" && d != m.Destinazione {
			c = append(c, "no monitor session 1 destination")
		}
		// «network»: la destinazione continua a far passare il traffico normale dell'apparato collegato.
		c = append(c, "monitor session 1 destination interface "+nomeCLI(m.Destinazione)+" network")
		for _, p := range sorgenti {
			c = append(c, "monitor session 1 source interface "+nomeCLI(p)+" both")
		}
		return c, nil
	}
	c = append(c, "no monitor session 1", "monitor session 1 destination interface "+m.Destinazione)
	for _, p := range sorgenti {
		c = append(c, "monitor session 1 source interface "+p)
	}
	return append(c, "monitor session 1 mode"), nil
}
