package motore

import (
	"bufio"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"fmt"
	"net"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"

	"golang.org/x/crypto/ssh"
)

// finto è uno switch di prova: tiene una sessione di mirror e risponde ai comandi veri dei due dialetti.
type finto struct {
	sync.Mutex
	ent       bool
	dest      string
	src       []string
	attiva    bool
	perde     string // sorgente che lo switch accetta e poi non tiene
	rifiuta   string // sorgente che lo switch rifiuta
	intervals bool   // scrive le sorgenti come intervallo
}

const provaEdge = `!System Description "USW-Pro-Aggregation, 7.1.26, Linux 4.4.153"
!System Software Version "7.1.26"
snmp-server sysname "SW-PROVA"
vlan database
vlan 2,4-7
exit
interface 0/3
description 'SFP_ 3 - MONITOR'
vlan tagging 2,4-7
exit
interface 0/8
description 'verso Magazzino'
vlan pvid 20
exit
interface 0/9
shutdown
exit
interface 0/31
addport 3/1
exit
interface lag 1
description 'gruppo'
exit
`

const statoEdge = `Port  Name  State Mode Status Type Flow
--------- ---- ---- ---- ---- ---- ----
0/3   SFP_ 3 - MONITOR   Up    Auto D   10G Full  DAC   Inactive
0/8   verso Magazzino    Up    10G Full  10G Full  10GBase-SR  Inactive
0/9                      Down  Auto D
0/31  SFP_ 31            Up    Auto D   25G Full  DAC   Inactive
`

const gruppiEdge = `Logical  Name Min State Trap Type Mbr Active
--------- ---- ---- ---- ---- ---- ---- ----
3/1  ch1  1  Up  Disabled  Dynamic  0/31  0/31
3/2  ch2  1  Down  Disabled  Static
`

const provaEnt = `hostname SW-ENT
interface TwoPointFiveGigabitEthernet8
 description "SENSORE"
 switchport general allowed vlan add 10,20 tagged
!
interface TenGigabitEthernet1
!
interface TenGigabitEthernet2
 description uplink
!
`

const statoEnt = `Port  Type  Duplex Speed Neg Flow State
tw8 2.5G-Copper Full 2500 Enabled Off Up Disabled
te1 10G-Fiber Full -- Enabled Off Down --
te2 10G-Fiber Full 10000 Enabled Off Up Disabled
`

func (f *finto) rispondi(c string) string {
	f.Lock()
	defer f.Unlock()
	if x, ok := strings.CutPrefix(c, "monitor session 1 source interface "); ok {
		x = nomeBreve(strings.TrimSuffix(x, " both"))
		if x == f.rifiuta {
			return "% Invalid input detected at '^' marker."
		}
		if x != f.perde {
			f.src = append(f.src, x)
		}
		return ""
	}
	if x, ok := strings.CutPrefix(c, "no monitor session 1 source interface "); ok {
		f.src = slices.DeleteFunc(f.src, func(s string) bool { return s == nomeBreve(x) })
		return ""
	}
	if x, ok := strings.CutPrefix(c, "monitor session 1 destination interface "); ok {
		f.dest = nomeBreve(strings.TrimSuffix(x, " network"))
		return ""
	}
	switch c {
	case "no monitor session 1":
		if f.ent {
			return "% Incomplete command."
		}
		if f.dest == "" {
			return "Error! Session does not exist."
		}
		f.dest, f.src, f.attiva = "", nil, false
	case "no monitor session 1 destination":
		f.dest = ""
	case "monitor session 1 mode":
		f.attiva = true
	case "show running-config":
		if f.ent {
			return provaEnt
		}
		t := provaEdge
		if f.dest != "" {
			t += "monitor session 1 destination interface " + f.dest + "\n"
		}
		if f.intervals {
			t += "monitor session 1 source interface 0/8-0/9\n"
		} else {
			for _, s := range f.src {
				t += "monitor session 1 source interface " + s + "\n"
			}
		}
		if f.attiva {
			t += "monitor session 1 mode\n"
		}
		return t
	case "show interfaces status all":
		return statoEdge
	case "show interface status":
		return statoEnt
	case "show port-channel brief":
		return gruppiEdge
	case "show monitor session 1":
		if f.dest == "" && f.src == nil {
			return ""
		}
		t := "Session 1:\n     Type: SPAN\n     Destination: " + f.dest + ", network port\n"
		for _, s := range f.src {
			t += "     Source: port " + s + ", both\n"
		}
		return t
	}
	return ""
}

// avvia mette in ascolto lo switch finto; password «giusta».
func (f *finto) avvia(t *testing.T) string {
	t.Helper()
	_, k, _ := ed25519.GenerateKey(rand.Reader)
	firma, _ := ssh.NewSignerFromKey(k)
	conf := &ssh.ServerConfig{PasswordCallback: func(_ ssh.ConnMetadata, p []byte) (*ssh.Permissions, error) {
		if string(p) == "giusta" {
			return nil, nil
		}
		return nil, errors.New("no")
	}}
	conf.AddHostKey(firma)
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go f.servi(c, conf)
		}
	}()
	return l.Addr().String()
}

func (f *finto) servi(c net.Conn, conf *ssh.ServerConfig) {
	_, canali, rich, err := ssh.NewServerConn(c, conf)
	if err != nil {
		return
	}
	go ssh.DiscardRequests(rich)
	for n := range canali {
		ch, rr, _ := n.Accept()
		go func() {
			for r := range rr {
				r.Reply(true, nil)
			}
		}()
		go f.riga(ch)
	}
}

func (f *finto) riga(ch ssh.Channel) {
	defer ch.Close()
	prompt := "SW-PROVA# "
	fmt.Fprint(ch, "\r\n\x1b[1mBusyBox\x1b[0m\r\n"+prompt)
	in := bufio.NewReader(ch)
	for {
		c, err := in.ReadString('\n')
		if err != nil {
			return
		}
		c = strings.TrimSpace(c)
		switch c {
		case "cli":
			if !f.ent {
				prompt = "(UBNT) >"
			}
		case "enable":
			if !f.ent {
				prompt = "(UBNT) #"
			}
		case "configure":
			if prompt = "(UBNT) (Config)#"; f.ent {
				prompt = "SW-ENT(config)# "
			}
		case "exit", "end":
			if prompt = "(UBNT) #"; f.ent {
				prompt = "SW-ENT# "
			}
		}
		fmt.Fprint(ch, c+"\r\n")
		righe := strings.Split(strings.TrimSuffix(f.rispondi(c), "\n"), "\n")
		for i, r := range righe {
			if r == "" && len(righe) == 1 {
				break
			}
			fmt.Fprint(ch, r+"\r\n")
			if i%10 == 9 && i < len(righe)-1 { // fine pagina: aspetta lo spazio
				avviso := "--More-- or (q)uit"
				if f.ent {
					avviso = "More: <space>,  Quit: q or CTRL+Z, One line: <return> "
				}
				fmt.Fprint(ch, avviso)
				if b, _ := in.ReadByte(); b != ' ' {
					return
				}
				fmt.Fprint(ch, "\r"+strings.Repeat(" ", len(avviso))+"\r")
			}
		}
		fmt.Fprint(ch, prompt)
	}
}

func entra(t *testing.T, f *finto) (*Switch, *Stato) {
	t.Helper()
	w, err := Apri(Accesso{Indirizzo: f.avvia(t), Utente: "admin", Password: "giusta"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(w.Chiudi)
	s, err := w.Leggi()
	if err != nil {
		t.Fatal(err)
	}
	return w, s
}

func TestAggregator(t *testing.T) {
	t.Parallel()
	f := &finto{}
	w, s := entra(t, f)
	if s.Nome != "SW-PROVA" || s.Modello != "USW-Pro-Aggregation" || s.Dialetto != EdgeSwitch || len(s.Porte) != 4 || len(s.Gruppi) != 2 {
		t.Fatalf("lettura: %+v", s)
	}
	p := *s.porta("0/8")
	if p.Descrizione != "verso Magazzino" || !p.Accesa || p.VLAN != 20 || p.Velocita != "10G" || p.Mezzo != "10GBase-SR" {
		t.Errorf("porta 0/8: %+v", p)
	}
	if p := s.porta("0/3"); !reflect.DeepEqual(p.Tagged, []int{2, 4, 5, 6, 7}) {
		t.Errorf("VLAN: %+v", p)
	}
	if !s.porta("0/9").Spenta || s.porta("0/9").Accesa || s.porta("0/31").Gruppo != "3/1" {
		t.Error("porta spenta o gruppo letti male")
	}
	// la prima volta «no monitor session 1» viene rifiutato: non è un problema
	e, err := w.Applica(s, Mirror{"0/3", []string{"3/1", "0/9", "0/8", "0/8"}})
	if err != nil || !e.OK || !reflect.DeepEqual(e.Stato.Sessione.Sorgenti, []string{"0/8", "0/9", "3/1"}) {
		t.Fatalf("applica: %+v, %v", e, err)
	}
	e, err = w.Applica(e.Stato, Mirror{"0/3", []string{"0/8"}})
	if err != nil || !e.OK || len(e.Stato.Sessione.Sorgenti) != 1 {
		t.Fatalf("riapplica: %+v, %v", e, err)
	}
}

func TestEnterprise(t *testing.T) {
	t.Parallel()
	f := &finto{ent: true, dest: "te1", src: []string{"tw8"}}
	w, s := entra(t, f)
	if s.Dialetto != Enterprise || s.Nome != "SW-ENT" || s.porta("te2").Velocita != "10G" || s.porta("tw8").Descrizione != "SENSORE" ||
		s.Sessione.Destinazione != "te1" {
		t.Fatalf("lettura: %+v", s)
	}
	e, err := w.Applica(s, Mirror{"tw8", []string{"te2"}})
	if err != nil || !e.OK || f.dest != "tw8" || !reflect.DeepEqual(f.src, []string{"te2"}) {
		t.Fatalf("applica: %+v, %v, finto %+v", e, err, f)
	}
}

// Rilievi UBI-01 e UBI-03 della revisione di fine 2026: «riuscito» detto senza controllare, e intervalli.
func TestNonDiceRiuscitoSeNonLoE(t *testing.T) {
	t.Parallel()
	w, s := entra(t, &finto{perde: "0/9"})
	e, err := w.Applica(s, Mirror{"0/3", []string{"0/8", "0/9"}})
	if err != nil || e.OK || !reflect.DeepEqual(e.Problemi, []string{"sorgenti mancanti: 0/9"}) {
		t.Errorf("sorgente persa: %+v, %v", e, err)
	}
	w, s = entra(t, &finto{rifiuta: "0/9"})
	e, err = w.Applica(s, Mirror{"0/3", []string{"0/8", "0/9"}})
	if err != nil || e.OK || len(e.Rifiutati) != 1 {
		t.Errorf("comando rifiutato: %+v, %v", e, err)
	}
	_, s = entra(t, &finto{dest: "0/3", attiva: true, intervals: true})
	if d := Differenze(s, Mirror{"0/3", []string{"0/8", "0/9"}}); d != nil {
		t.Errorf("intervallo: %v", d)
	}
}

func TestAccesso(t *testing.T) {
	t.Parallel()
	ind := (&finto{}).avvia(t)
	if _, err := Apri(Accesso{Indirizzo: ind, Utente: "admin", Password: "sbagliata"}); !errors.Is(err, ErrPassword) {
		t.Errorf("password sbagliata: %v", err)
	}
	if _, err := Apri(Accesso{Indirizzo: ind, Utente: "admin", Password: "giusta", Impronta: "SHA256:altra"}); !errors.Is(err, ErrImpronta) {
		t.Errorf("chiave cambiata: %v", err)
	}
}

func TestComandiSbagliati(t *testing.T) {
	s := &Stato{Porte: []*Porta{{ID: "0/1"}, {ID: "0/2"}}}
	for _, m := range []Mirror{{"", []string{"0/1"}}, {"0/1", nil}, {"0/1", []string{"0/1"}}, {"0/1", []string{"0/7"}}, {"0/1\nreload", []string{"0/2"}}} {
		if c, err := Comandi(s, m); err == nil {
			t.Errorf("%+v accettato: %v", m, c)
		}
	}
}

func TestArchivio(t *testing.T) {
	a := Archivio{filepath.Join(t.TempDir(), "x", "switch.json")}
	if v, err := a.Leggi(); v != nil || err != nil {
		t.Fatal(v, err)
	}
	voluto := []Voce{{Nome: "Prova", Indirizzo: "192.0.2.10", Utente: "admin", Mirror: &Mirror{"0/3", []string{"0/8"}}}}
	if err := a.Scrivi(voluto); err != nil {
		t.Fatal(err)
	}
	if v, err := a.Leggi(); err != nil || !reflect.DeepEqual(v, voluto) {
		t.Fatal(v, err)
	}
}
