package motore

import (
	"cmp"
	"encoding/binary"
	"errors"
	"fmt"
	"net"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
)

// Vicino è un apparato che si annuncia su una porta dello switch.
type Vicino struct {
	Porta     string   `json:"porta"`
	Nome      string   `json:"nome"`
	SuaPorta  string   `json:"sua_porta"` // la porta all'altro capo
	Indirizzo string   `json:"indirizzo"`
	Modello   string   `json:"modello"`
	MAC       string   `json:"mac"`
	Da        []string `json:"da"` // LLDP, CDP, MNDP
}

// Fonte dice com'è andata la lettura di un protocollo: «nessun vicino» e «non lo so» sono due cose diverse.
type Fonte struct {
	Nome    string `json:"nome"`
	Trovati int    `json:"trovati"`
	Letta   bool   `json:"letta"`
	Assente bool   `json:"assente"` // lo switch non ha il comando
	Nota    string `json:"nota"`    // perché non si è letta, o cosa manca
}

// errAssente: gli switch UniFi, per esempio, non hanno CDP.
var errAssente = errors.New("lo switch non ha questo comando")

const mac = `(?:[0-9A-Fa-f]{2}:){5}[0-9A-Fa-f]{2}`

var (
	reRifiutato  = regexp.MustCompile(`(?m)^\s*(?:%|\^\s*$)|: not found\s*$|^Unknown command`)
	reTratti     = regexp.MustCompile(`^\s*-+(?:\s+-+){2,}\s*$`)
	reSoloMAC    = regexp.MustCompile(`^` + mac + `$`)
	reIndirizzo  = regexp.MustCompile(`^\d+\.\d+\.\d+\.\d+$`)
	reCampoCDP   = regexp.MustCompile(`^(Device ID|IP Address|Platform|Interface|Port ID)(?:[\s.:]{2,}|\s*:\s*| )(\S.*)$`)
	reTabellaMAC = regexp.MustCompile(`(?i)(?:^|\s)(?:[0-9a-f]{2}:){0,2}(` + mac + `)\s+(?:.*\s)?(\d+/\d+|(?:gi|tw|te)\d+)(?:\s|$)`)
)

// LeggiVicini aggiunge a s chi si annuncia su ogni porta. LLDP e CDP li dà lo switch. MNDP, l'annuncio di MikroTik,
// lo switch non lo legge: gli annunci arrivano da AscoltaMNDP e la porta si trova dalla tabella degli indirizzi.
// Non dà mai errore: ciò che non si riesce a leggere è scritto in s.Fonti. Va usato per ultimo sul collegamento.
func (w *Switch) LeggiVicini(s *Stato, mikrotik []Vicino, errMNDP error) {
	s.Vicini, s.Fonti = nil, nil
	w.quiete = 100 * time.Millisecond // tanti comandi brevi
	pagine, lldp, cdp, tabella := "terminal length 0", w.lldpEdge, w.cdpEdge, "show mac-addr-table"
	switch s.Dialetto {
	case Enterprise:
		pagine, lldp, cdp, tabella = "terminal datadump", w.lldpEnterprise, w.cdpEnterprise, "show mac address-table"
	case ProMax:
		lldp, cdp, tabella = w.lldpProMax, w.cdpEnterprise, ""
	}
	w.comando(pagine, 5*time.Second) // toglie le pagine per questo collegamento; se non lo capisce si girano come sempre
	for _, f := range []struct {
		nome  string
		leggi func() ([]Vicino, error)
	}{{"LLDP", lldp}, {"CDP", cdp}, {"MNDP", func() ([]Vicino, error) {
		if errMNDP != nil || len(mikrotik) == 0 {
			return nil, errMNDP
		}
		if tabella == "" {
			return abbina(mikrotik, w.tabellaProMax(s)), nil
		}
		t, err := w.chiedi(tabella, time.Minute)
		return abbina(mikrotik, t), err
	}}} {
		v, err := f.leggi()
		x := Fonte{Nome: f.nome, Trovati: len(v), Letta: err == nil}
		if err != nil {
			x.Nota, x.Assente = err.Error(), errors.Is(err, errAssente)
		} else if f.nome == "MNDP" && len(v) < len(mikrotik) {
			x.Nota = fmt.Sprintf("%d MikroTik rispondono a questo computer, %d passano da questo switch", len(mikrotik), len(v))
		}
		s.Fonti = append(s.Fonti, x)
		for _, y := range v {
			s.aggiungiVicino(y, f.nome)
		}
	}
	slices.SortStableFunc(s.Vicini, func(a, b Vicino) int { return slices.Index(protocolli, a.Da[0]) - slices.Index(protocolli, b.Da[0]) })
}

var protocolli = []string{"LLDP", "CDP", "MNDP"}

// aggiungiVicino unisce gli annunci dello stesso apparato sulla stessa porta.
func (s *Stato) aggiungiVicino(v Vicino, da string) {
	v.Porta, v.MAC = nomeBreve(v.Porta), strings.ToUpper(v.MAC)
	for _, c := range []*string{&v.Nome, &v.SuaPorta, &v.Indirizzo, &v.Modello} {
		*c = leggibile(*c)
	}
	if v.Porta == "" || cmp.Or(v.Nome, v.MAC, v.Indirizzo) == "" {
		return
	}
	for i := range s.Vicini {
		x := &s.Vicini[i]
		if x.Porta != v.Porta || !(x.Nome != "" && strings.EqualFold(x.Nome, v.Nome) || x.MAC != "" && x.MAC == v.MAC || x.Indirizzo != "" && x.Indirizzo == v.Indirizzo) {
			continue
		}
		x.Nome, x.SuaPorta, x.Indirizzo = cmp.Or(x.Nome, v.Nome), cmp.Or(x.SuaPorta, v.SuaPorta), cmp.Or(x.Indirizzo, v.Indirizzo)
		x.Modello, x.MAC = cmp.Or(x.Modello, v.Modello), cmp.Or(x.MAC, v.MAC)
		if !slices.Contains(x.Da, da) {
			x.Da = append(x.Da, da)
		}
		return
	}
	v.Da = []string{da}
	s.Vicini = append(s.Vicini, v)
}

// leggibile toglie da un testo annunciato da altri ciò che non si stampa, e lo accorcia.
func leggibile(s string) string {
	s = strings.TrimSpace(strings.Map(func(r rune) rune {
		if !unicode.IsPrint(r) {
			return ' '
		}
		return r
	}, s))
	if r := []rune(s); len(r) > 160 {
		return string(r[:160]) + "…"
	}
	return s
}

// chiedi manda un comando di lettura. Se lo switch non lo conosce è un errore, non una risposta vuota.
func (w *Switch) chiedi(c string, max time.Duration) (string, error) {
	r, err := w.comando(c, max)
	if err == nil && reRifiutato.MatchString(r) {
		err = errAssente
	}
	if w.traccia != nil {
		w.traccia(c, r, err)
	}
	return r, err
}

// lldpEdge legge il riassunto e poi, per ogni porta con un vicino, il dettaglio: nel riassunto i nomi sono tagliati.
func (w *Switch) lldpEdge() ([]Vicino, error) {
	t, err := w.chiedi("show lldp remote-device all", 20*time.Second)
	if err != nil {
		return nil, err
	}
	var r []Vicino
	visti := map[string]bool{}
	for _, c := range righeTabella(t, 0) {
		if len(c) < 5 || !portaValida(c[0]) || c[2] == "" || visti[c[0]] {
			continue
		}
		visti[c[0]] = true
		d, err := w.chiedi("show lldp remote-device detail "+c[0], 10*time.Second)
		if err != nil {
			return r, err
		}
		v := dettaglioLLDP(c[0], d)
		if v == nil {
			v = []Vicino{annuncio(c[0], c[2], c[3], c[4])}
		}
		r = append(r, v...)
	}
	return r, nil
}

// annuncio interpreta le colonne comuni ai due dialetti: chi è, da che porta, come si chiama.
func annuncio(porta, chi, sua, nome string) Vicino {
	v := Vicino{Porta: porta, Nome: nome}
	switch {
	case reSoloMAC.MatchString(chi):
		v.MAC = chi
	case reIndirizzo.MatchString(chi):
		v.Indirizzo = chi
	default:
		v.Nome = cmp.Or(nome, chi)
	}
	if !reSoloMAC.MatchString(sua) { // un MAC non dice quale porta è
		v.SuaPorta = sua
	} else if v.MAC == "" {
		v.MAC = sua
	}
	return v
}

// dettaglioLLDP interpreta «show lldp remote-device detail 0/7»: un blocco per ogni apparato visto sulla porta.
func dettaglioLLDP(porta, testo string) []Vicino {
	var r []Vicino
	var chi, sua, nome, descr string
	var modello, ind string
	chiudi := func() {
		if chi != "" {
			v := annuncio(porta, chi, sua, nome)
			v.SuaPorta, v.Modello, v.Indirizzo = cmp.Or(v.SuaPorta, descr), modello, cmp.Or(ind, v.Indirizzo)
			r = append(r, v)
		}
		chi, sua, nome, descr, modello, ind = "", "", "", "", "", ""
	}
	for _, x := range strings.Split(testo, "\n") {
		k, v, _ := strings.Cut(strings.TrimSpace(x), ":")
		v = strings.TrimSpace(v)
		switch k {
		case "Remote Identifier":
			chiudi()
		case "Chassis ID":
			chi = v
		case "Port ID":
			sua = v
		case "System Name":
			nome = v
		case "System Description":
			modello = v
		case "Port Description":
			descr = v
		case "Address":
			if ind == "" && reIndirizzo.MatchString(v) {
				ind = v
			}
		}
	}
	chiudi()
	return r
}

// cdpEdge: sugli EdgeSwitch CDP si chiama ISDP.
func (w *Switch) cdpEdge() ([]Vicino, error) {
	t, err := w.chiedi("show isdp neighbors detail", 20*time.Second)
	if err != nil {
		return nil, err
	}
	var r []Vicino
	for _, x := range strings.Split(t, "\n") {
		m := reCampoCDP.FindStringSubmatch(strings.TrimSpace(x))
		if m == nil {
			continue
		}
		if m[1] == "Device ID" {
			r = append(r, annuncio("", m[2], "", ""))
			continue
		}
		if len(r) == 0 {
			continue
		}
		v := &r[len(r)-1]
		switch m[1] {
		case "IP Address":
			v.Indirizzo = cmp.Or(v.Indirizzo, m[2])
		case "Platform":
			v.Modello = m[2]
		case "Interface":
			v.Porta = m[2]
		case "Port ID":
			v.SuaPorta = m[2]
		}
	}
	return r, nil
}

func (w *Switch) lldpEnterprise() ([]Vicino, error) {
	t, err := w.chiedi("show lldp neighbors", 20*time.Second)
	if err != nil {
		return nil, err
	}
	var r []Vicino
	for _, c := range righeTabella(t, 0) {
		if len(c) >= 4 && portaValida(nomeBreve(c[0])) {
			r = append(r, annuncio(c[0], c[1], c[2], c[3]))
		}
	}
	return r, nil
}

func (w *Switch) cdpEnterprise() ([]Vicino, error) {
	t, err := w.chiedi("show cdp neighbors", 20*time.Second)
	if err != nil {
		return nil, err
	}
	var r []Vicino
	for _, c := range righeTabella(t, 1) {
		if len(c) >= 7 && portaValida(nomeBreve(c[1])) {
			v := annuncio(c[1], c[0], c[6], "")
			v.Modello = c[5]
			r = append(r, v)
		}
	}
	return r, nil
}

// righeTabella taglia una tabella secondo la riga di trattini sotto i titoli. Un valore lungo va a capo dentro la sua
// colonna: la riga senza porta si unisce a quella prima (porta nella prima colonna) o a quella dopo.
func righeTabella(testo string, porta int) [][]string {
	var inizi []int
	var r [][]string
	var sospesa []string
	for _, x := range strings.Split(testo, "\n") {
		if reTratti.MatchString(x) {
			inizi, sospesa = nil, nil
			for i := range x {
				if x[i] == '-' && (i == 0 || x[i-1] != '-') {
					inizi = append(inizi, i)
				}
			}
			continue
		}
		if inizi == nil || strings.TrimSpace(x) == "" {
			continue
		}
		c := make([]string, len(inizi))
		for i, a := range inizi {
			b := len(x)
			if i+1 < len(inizi) {
				b = min(b, inizi[i+1])
			}
			if a < b {
				c[i] = strings.TrimSpace(x[a:b])
			}
		}
		if c[porta] != "" {
			for i := range sospesa {
				c[i] = sospesa[i] + c[i]
			}
			r, sospesa = append(r, c), nil
		} else if porta > 0 {
			for i := range sospesa {
				c[i] = sospesa[i] + c[i]
			}
			sospesa = c
		} else if len(r) > 0 {
			for i := range c {
				r[len(r)-1][i] += c[i]
			}
		}
	}
	return r
}

// abbina dà a ogni MikroTik la porta da cui lo switch ne conosce l'indirizzo fisico. Chi non c'è si toglie.
func abbina(mikrotik []Vicino, tabella string) []Vicino {
	porte := map[string]string{}
	for _, x := range strings.Split(tabella, "\n") {
		if m := reTabellaMAC.FindStringSubmatch(x); m != nil {
			porte[strings.ToUpper(m[1])] = m[2]
		}
	}
	var r []Vicino
	for _, v := range mikrotik {
		if p := porte[strings.ToUpper(v.MAC)]; p != "" {
			v.Porta = p
			r = append(r, v)
		}
	}
	return r
}

// Annunci raccoglie i MikroTik delle reti di questo computer. Le prove la sostituiscono, per non toccare la rete.
var Annunci = func() ([]Vicino, error) { return AscoltaMNDP(5 * time.Second) }

type annunci struct {
	v   []Vicino
	err error
}

// inAscolto raccoglie gli annunci mentre si legge lo switch.
func inAscolto() <-chan annunci {
	c := make(chan annunci, 1)
	go func() {
		v, err := Annunci()
		c <- annunci{v, err}
	}()
	return c
}

// LeggiTutto legge porte, gruppi e mirror, e poi chi c'è dietro ogni porta.
func (w *Switch) LeggiTutto() (*Stato, error) {
	c := inAscolto()
	s, err := w.Leggi()
	if err != nil {
		return nil, err
	}
	mk := <-c
	w.LeggiVicini(s, mk.v, mk.err)
	return s, nil
}

const portaMNDP = 5678

// AscoltaMNDP chiede ai MikroTik di annunciarsi, come fa WinBox, e raccoglie le risposte. Si sentono solo quelli
// nelle reti a cui questo computer è collegato: un annuncio non passa i router.
func AscoltaMNDP(durata time.Duration) ([]Vicino, error) {
	c, err := net.ListenUDP("udp4", &net.UDPAddr{Port: portaMNDP})
	if err != nil {
		return nil, fmt.Errorf("la porta %d di questo computer è occupata, forse da WinBox aperto", portaMNDP)
	}
	defer c.Close()
	schede, err := net.Interfaces()
	if err != nil {
		return nil, err
	}
	mandati, rifiuto := 0, errors.New("questo computer non ha una rete locale")
	for _, s := range schede {
		if s.Flags&net.FlagUp == 0 || s.Flags&net.FlagBroadcast == 0 {
			continue
		}
		ind, _ := s.Addrs()
		for _, a := range ind {
			n, ok := a.(*net.IPNet)
			if !ok || n.IP.To4() == nil || len(n.Mask) != net.IPv4len {
				continue
			}
			tutti := make(net.IP, net.IPv4len)
			for i, b := range n.IP.To4() {
				tutti[i] = b | ^n.Mask[i]
			}
			if _, err := c.WriteToUDP(make([]byte, 4), &net.UDPAddr{IP: tutti, Port: portaMNDP}); err != nil {
				rifiuto = fmt.Errorf("questo computer non può chiedere ai MikroTik di annunciarsi: %w", err)
			} else {
				mandati++
			}
		}
	}
	if mandati == 0 {
		return nil, rifiuto
	}
	c.SetReadDeadline(time.Now().Add(durata))
	var r []Vicino
	b := make([]byte, 1500)
	for {
		n, da, err := c.ReadFromUDP(b)
		if err != nil {
			return r, nil // tempo finito
		}
		v, ok := annuncioMNDP(b[:n])
		if !ok || slices.ContainsFunc(r, func(x Vicino) bool { return x.MAC == v.MAC }) {
			continue
		}
		v.Indirizzo = cmp.Or(v.Indirizzo, da.IP.String())
		r = append(r, v)
	}
}

// annuncioMNDP: quattro byte di testata, poi campi con tipo e lunghezza di due byte ciascuno.
func annuncioMNDP(d []byte) (Vicino, bool) {
	var v Vicino
	marca := ""
	for d = d[min(4, len(d)):]; len(d) >= 4; {
		tipo, n := binary.BigEndian.Uint16(d), int(binary.BigEndian.Uint16(d[2:]))
		if n > len(d)-4 {
			break
		}
		x := d[4 : 4+n]
		switch {
		case tipo == 1 && n == 6:
			v.MAC = strings.ToUpper(net.HardwareAddr(x).String())
		case tipo == 5:
			v.Nome = string(x)
		case tipo == 8:
			marca = string(x)
		case tipo == 12:
			v.Modello = string(x)
		case tipo == 16:
			v.SuaPorta = string(x)
		case tipo == 17 && n == 4:
			v.Indirizzo = net.IP(x).String()
		}
		d = d[4+n:]
	}
	v.Modello = strings.TrimSpace(marca + " " + v.Modello)
	return v, v.MAC != ""
}
