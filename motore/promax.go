package motore

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// I Pro Max hanno una riga di comando loro, la stessa famiglia dei Cisco Business 220: porte «gi1», «tw3», «te1», gruppi
// «lag1», sessioni di mirror da 1 a 4. Visto su uno USW-Pro-Max-48-PoE vero il 28/12/2026:
//   - «cli» porta già dove si configura: «enable» non esiste;
//   - non c'è un comando che dica quali porte sono accese: lo dice «swctrl port show», nella shell di partenza, coi
//     numeri scritti sullo switch. La porta 33 è «tw1»: conta l'ordine;
//   - alla fine della prima pagina si ferma: serve «terminal length 0».

const (
	shellInfo  = "info"
	shellPorte = "swctrl port show"
	shellMAC   = "swctrl mac show"
)

var (
	reProMax     = regexp.MustCompile(`(?m)^interface (?:gi|tw|te)\d+\s*$`)
	reIfProMax   = regexp.MustCompile(`^interface ((?:gi|tw|te)\d+)$`)
	reVLANProMax = regexp.MustCompile(`^switchport hybrid allowed vlan add (\S+) tagged$`)
	rePorteShell = regexp.MustCompile(`^[A-Z]*\s*(\d+)\s+([UD])/([UD])\s+(\d+)[FH]\s`)
	reMACShell   = regexp.MustCompile(`^\s*(\d+)\s+\d+\s+(` + mac + `)\s`)
	reMirror     = regexp.MustCompile(`^mirror session 1 (destination|source) interfaces? (\S+)`)
)

// daShell fa, prima di entrare nella riga di comando, le domande a cui risponde solo la shell di partenza.
func (w *Switch) daShell() error {
	w.shell = map[string]string{}
	for _, c := range []string{shellInfo, shellPorte, shellMAC} {
		r, err := w.comando(c, 15*time.Second)
		if err != nil {
			return err
		}
		w.shell[c] = r
		if !strings.Contains(w.info("Model"), "Pro-Max") {
			return nil // agli altri modelli il resto non serve
		}
	}
	return nil
}

// info prende un campo dalla risposta di «info»: Model, Version, Hostname.
func (w *Switch) info(campo string) string {
	for _, r := range strings.Split(w.shell[shellInfo], "\n") {
		if v, ok := strings.CutPrefix(strings.TrimSpace(r), campo+":"); ok {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

// leggiConfigProMax interpreta la running-config. I gruppi restano scritti sulle porte: il mirror si fa porta per porta.
func (s *Stato) leggiConfigProMax(testo string) {
	var p *Porta
	s.Sessione = Sessione{}
	for _, r := range strings.Split(testo, "\n") {
		r = strings.TrimSpace(r)
		if strings.HasPrefix(r, "interface ") {
			p = nil
			if m := reIfProMax.FindStringSubmatch(r); m != nil {
				p = s.porta(m[1])
			}
			continue
		}
		if m := reMirror.FindStringSubmatch(r); m != nil && m[1] == "destination" {
			s.Sessione.Destinazione = m[2]
		} else if m != nil {
			s.Sessione.Sorgenti = append(s.Sessione.Sorgenti, espandi(m[2])...)
		}
		switch {
		case r == "!":
			p = nil
		case p == nil:
		case strings.HasPrefix(r, "description "):
			p.Descrizione = strings.Trim(strings.TrimPrefix(r, "description "), `" `)
		case r == "shutdown":
			p.Spenta = true
		case strings.HasPrefix(r, "switchport hybrid pvid "):
			p.VLAN, _ = strconv.Atoi(strings.TrimPrefix(r, "switchport hybrid pvid "))
		case strings.HasPrefix(r, "lag "):
			p.Gruppo = "lag" + strings.Fields(r)[1]
		default:
			if m := reVLANProMax.FindStringSubmatch(r); m != nil {
				p.Tagged = append(p.Tagged, listaVLAN(m[1])...)
			}
		}
	}
}

// leggiPorteProMax interpreta «swctrl port show». La porta numero n è la n-esima dello switch.
func (s *Stato) leggiPorteProMax(testo string) error {
	n := 0
	for _, r := range strings.Split(testo, "\n") {
		m := rePorteShell.FindStringSubmatch(strings.TrimSpace(r))
		if m == nil {
			continue
		}
		n++
		if x, _ := strconv.Atoi(m[1]); x != n || n > len(s.Porte) {
			break
		}
		p := s.Porte[n-1]
		p.Numero = n
		p.Spenta, p.Accesa = p.Spenta || m[2] == "D", m[3] == "U"
		if p.Accesa {
			p.Velocita = velocita(m[4])
		}
	}
	if n != len(s.Porte) {
		return errors.New("non si riesce a sapere quali porte sono accese: salva un rapporto di lettura")
	}
	return nil
}

// leggiSessioneProMax interpreta «show mirror», che elenca quattro sessioni: qui conta la prima. Come scrive una sessione
// configurata lo dicono solo i manuali della famiglia («Source RX Port», «Source TX Port»): se non la si riconosce vale
// ciò che c'è nella running-config.
func (s *Stato) leggiSessioneProMax(testo string) {
	prima, chiave := false, ""
	letti := map[string][]string{}
	for _, r := range strings.Split(strings.ToLower(testo), "\n") {
		r = strings.TrimSpace(r)
		if strings.HasPrefix(r, "session ") {
			prima, chiave = strings.HasPrefix(r, "session 1 "), ""
			continue
		}
		k, v, ok := strings.Cut(r, ":")
		if ok {
			chiave = strings.TrimSpace(k)
		} else {
			v = r // elenco andato a capo
		}
		if !prima || chiave == "" {
			continue
		}
		for _, x := range rePortaEnt.FindAllString(v, -1) {
			letti[chiave] = append(letti[chiave], espandi(x)...)
		}
	}
	var destinazione string
	var rx, tx, sorgenti []string
	for k, v := range letti {
		switch {
		case strings.HasPrefix(k, "destination"):
			destinazione = v[0]
		case strings.Contains(k, "rx"):
			rx = ordinate(v)
		case strings.Contains(k, "tx"):
			tx = ordinate(v)
		case strings.Contains(k, "source"):
			sorgenti = append(sorgenti, v...)
		}
	}
	x := &s.Sessione
	x.UnaDirezione = !slices.Equal(rx, tx)
	if sorgenti = append(append(sorgenti, rx...), tx...); destinazione != "" && len(sorgenti) > 0 {
		x.Destinazione, x.Sorgenti = destinazione, sorgenti
	}
	x.Sorgenti = ordinate(x.Sorgenti)
	x.Attiva = x.Destinazione != "" && len(x.Sorgenti) > 0
}

// leggiProMax legge porte e mirror.
func (w *Switch) leggiProMax(s *Stato, conf string) error {
	s.leggiConfigProMax(conf)
	s.ordina()
	if err := s.leggiPorteProMax(w.shell[shellPorte]); err != nil {
		return err
	}
	se, err := w.comando("show mirror", 10*time.Second)
	if err != nil {
		return err
	}
	s.leggiSessioneProMax(se)
	s.Nome, s.Firmware = w.info("Hostname"), w.info("Version")
	return nil
}

// comandiProMax: le sorgenti vanno in una riga sola, così vale sia se il comando aggiunge sia se sostituisce.
func comandiProMax(s *Stato, destinazione string, sorgenti []string) ([]string, error) {
	if g := s.porta(destinazione).Gruppo; g != "" {
		return nil, fmt.Errorf("la porta %s fa parte del gruppo %s: su questo switch non può ricevere la copia", destinazione, g)
	}
	return []string{"no mirror session 1", "mirror session 1 destination interface " + destinazione,
		"mirror session 1 source interfaces " + raccogli(sorgenti) + " both"}, nil
}

// raccogli scrive le porte come le scrive lo switch: «gi1-9,gi12,tw3». Le vuole già in ordine.
func raccogli(porte []string) string {
	var r []string
	for i := 0; i < len(porte); {
		m := reBreve.FindStringSubmatch(porte[i])
		if m == nil {
			r = append(r, porte[i])
			i++
			continue
		}
		a, _ := strconv.Atoi(m[2])
		b := a
		for i++; i < len(porte) && porte[i] == m[1]+strconv.Itoa(b+1); i++ {
			b++
		}
		x := porte[i-1]
		if b > a {
			x = fmt.Sprintf("%s%d-%d", m[1], a, b)
		}
		r = append(r, x)
	}
	return strings.Join(r, ",")
}

// lldpProMax: le colonne sono divise da «|».
func (w *Switch) lldpProMax() ([]Vicino, error) {
	t, err := w.chiedi("show lldp neighbor", 20*time.Second)
	if err != nil {
		return nil, err
	}
	var r []Vicino
	for _, x := range strings.Split(t, "\n") {
		c := strings.Split(x, "|")
		for i := range c {
			c[i] = strings.TrimSpace(c[i])
		}
		if len(c) >= 4 && reBreve.MatchString(c[0]) {
			r = append(r, annuncio(c[0], c[1], c[2], c[3]))
		}
	}
	return r, nil
}

// tabellaProMax porta «swctrl mac show», che comincia dal numero della porta, alla forma che legge abbina.
func (w *Switch) tabellaProMax(s *Stato) string {
	var b strings.Builder
	for _, r := range strings.Split(w.shell[shellMAC], "\n") {
		if m := reMACShell.FindStringSubmatch(r); m != nil {
			if n, _ := strconv.Atoi(m[1]); n > 0 && n <= len(s.Porte) {
				fmt.Fprintf(&b, "%s %s\n", m[2], s.Porte[n-1].ID)
			}
		}
	}
	return b.String()
}
