package motore

import (
	"errors"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/grandir66/UnifiMultimirror/internal/finto"
)

// nelle prove non si manda niente in rete: due MikroTik, uno solo dietro lo switch finto
func init() {
	Annunci = func() ([]Vicino, error) {
		return []Vicino{{Nome: "MK-SEDE", MAC: "02:00:00:00:00:4D", SuaPorta: "ether1", Indirizzo: "192.0.2.77", Modello: "MikroTik RB5009"},
			{Nome: "MK-ALTROVE", MAC: "02:00:00:00:00:99"}}, nil
	}
}

func avvia(t *testing.T, f *finto.Switch) string {
	ind, chiudi := f.Avvia()
	t.Cleanup(chiudi)
	return ind
}

func entra(t *testing.T, f *finto.Switch) (*Switch, *Stato) {
	t.Helper()
	w, err := Apri(Accesso{Indirizzo: avvia(t, f), Utente: "admin", Password: "giusta"})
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
	f := &finto.Switch{}
	w, s := entra(t, f)
	if s.Nome != "SW-PROVA" || s.Modello != "USW-Pro-Aggregation" || s.Dialetto != EdgeSwitch || len(s.Porte) != 5 || len(s.Gruppi) != 2 {
		t.Fatalf("lettura: %+v", s)
	}
	p := *s.porta("0/8")
	if p.Descrizione != "verso Magazzino" || !p.Accesa || p.VLAN != 20 || p.Velocita != "10G" || p.Mezzo != "10GBase-SR" {
		t.Errorf("porta 0/8: %+v", p)
	}
	if p := s.porta("0/12"); p.Velocita != "1G" || p.Mezzo != "Copper" { // come le scrive il 48 PoE
		t.Errorf("porta 0/12: %+v", p)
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
	f := &finto.Switch{Enterprise: true, Dest: "te1", Src: []string{"tw8"}}
	w, s := entra(t, f)
	if s.Dialetto != Enterprise || s.Nome != "SW-ENT" || s.porta("te2").Velocita != "10G" || s.porta("tw8").Descrizione != "SENSORE" ||
		s.Sessione.Destinazione != "te1" {
		t.Fatalf("lettura: %+v", s)
	}
	e, err := w.Applica(s, Mirror{"tw8", []string{"te2"}})
	if err != nil || !e.OK || f.Dest != "tw8" || !reflect.DeepEqual(f.Src, []string{"te2"}) {
		t.Fatalf("applica: %+v, %v, finto %+v", e, err, f)
	}
}

// Rilievi UBI-01 e UBI-03 della revisione di fine 2026: «riuscito» detto senza controllare, e intervalli.
func TestNonDiceRiuscitoSeNonLoE(t *testing.T) {
	t.Parallel()
	w, s := entra(t, &finto.Switch{Perde: "0/9"})
	e, err := w.Applica(s, Mirror{"0/3", []string{"0/8", "0/9"}})
	if err != nil || e.OK || !reflect.DeepEqual(e.Problemi, []string{"sorgenti mancanti: 0/9"}) {
		t.Errorf("sorgente persa: %+v, %v", e, err)
	}
	w, s = entra(t, &finto.Switch{Rifiuta: "0/9"})
	e, err = w.Applica(s, Mirror{"0/3", []string{"0/8", "0/9"}})
	if err != nil || e.OK || len(e.Rifiutati) != 1 {
		t.Errorf("comando rifiutato: %+v, %v", e, err)
	}
	_, s = entra(t, &finto.Switch{Dest: "0/3", Attiva: true, Intervalli: true})
	if d := Differenze(s, Mirror{"0/3", []string{"0/8", "0/9"}}); d != nil {
		t.Errorf("intervallo: %v", d)
	}
}

func TestAccesso(t *testing.T) {
	t.Parallel()
	ind := avvia(t, &finto.Switch{})
	if _, err := Apri(Accesso{Indirizzo: ind, Utente: "admin", Password: "sbagliata"}); !errors.Is(err, ErrPassword) {
		t.Errorf("password sbagliata: %v", err)
	}
	if _, err := Apri(Accesso{Indirizzo: ind, Utente: "admin", Password: "giusta", Impronta: "SHA256:altra"}); !errors.Is(err, ErrImpronta) {
		t.Errorf("chiave cambiata: %v", err)
	}
}

func TestRapporto(t *testing.T) {
	t.Parallel()
	leggi := func(f *finto.Switch) string {
		r, err := Rapporto(Accesso{Indirizzo: avvia(t, f), Utente: "admin", Password: "giusta"})
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	r := leggi(&finto.Switch{Dest: "0/3", Src: []string{"0/8"}, Attiva: true})
	for _, no := range []string{"5f4dcc3b5aa7", "comunitafinta", "MIIB", "giusta"} {
		if strings.Contains(r, no) {
			t.Errorf("nel rapporto c'è %q", no)
		}
	}
	for _, si := range []string{"interface 0/8", "description 'verso Magazzino'", "username ‹riga nascosta›", "monitor session 1 source interface 0/8", "3/1  ch1", "provato: true", "Mirror: 0/3 ← 0/8", "0/8 → SW-CORE-CON-UN-NOME-LUNGO, porta Port 49", "===== show lldp remote-device detail 0/8", "MNDP: 1 vicini"} {
		if !strings.Contains(r, si) {
			t.Errorf("nel rapporto manca %q\n%s", si, r)
		}
	}
	// uno switch senza riga di comando: è il caso per cui il rapporto serve
	if r = leggi(&finto.Switch{SenzaCLI: true}); !strings.Contains(r, "-ash: cli: not found") || !strings.Contains(r, "non si riconosce nessuna porta") {
		t.Error(r)
	}
	if r = leggi(&finto.Switch{ProMax: true}); !strings.Contains(r, "Tipo: promax") || !strings.Contains(r, "Porte: 7") || !strings.Contains(r, "LLDP: 3 vicini") || strings.Contains(r, "5f4dcc") {
		t.Error(r)
	}
	if _, s := entra(t, &finto.Switch{Enterprise: true}); s.Provato() {
		t.Error("l'Enterprise non è ancora provato")
	}
}

func TestVicini(t *testing.T) {
	t.Parallel()
	leggi := func(f *finto.Switch) *Stato {
		w, _ := entra(t, f)
		s, err := w.LeggiTutto()
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	s := leggi(&finto.Switch{})
	if x := []Vicino{
		{"0/8", "SW-CORE-CON-UN-NOME-LUNGO", "Port 49", "192.0.2.8", "USW-Pro-48-PoE, 7.6.11", "02:00:00:00:00:08", []string{"LLDP", "CDP"}},
		{"0/31", "telefono", "LAN", "192.0.2.75", "", "02:00:00:00:00:75", []string{"LLDP"}},
		{"0/31", "", "", "", "", "02:00:00:00:00:31", []string{"LLDP"}},
		{"3/1", "MK-SEDE", "ether1", "192.0.2.77", "MikroTik RB5009", "02:00:00:00:00:4D", []string{"MNDP"}},
	}; !reflect.DeepEqual(s.Vicini, x) {
		t.Errorf("vicini:\n%+v\nattesi:\n%+v", s.Vicini, x)
	}
	if s.Fonti[0].Trovati != 3 || s.Fonti[1] != (Fonte{"CDP", 1, true, false, ""}) || !strings.HasPrefix(s.Fonti[2].Nota, "2 MikroTik rispondono") {
		t.Errorf("%+v", s.Fonti)
	}
	// un comando che lo switch non ha non è «nessun vicino», e il nome andato a capo si ricompone
	s = leggi(&finto.Switch{Enterprise: true})
	if len(s.Vicini) != 1 || s.Vicini[0].Porta != "te2" || s.Vicini[0].Nome != "SW-CORE-CON-UN-NOME-LUNGO" || s.Vicini[0].SuaPorta != "Port 50" || !s.Fonti[1].Assente || s.Fonti[1].Nota == "" {
		t.Errorf("%+v %+v", s.Vicini, s.Fonti)
	}
	// una riga vera dalla tabella di un USW-48-500, e un Device ID di CDP andato a capo
	if r := righeTabella("--------- -------  --------------------  ------------------  ------------------\n0/9        19      198.51.100.7          08:00:0F:00:00:01   regDN 1179,MIT ...", 0); len(r) != 1 || r[0][1] != "19" || r[0][4] != "regDN 1179,MIT ..." {
		t.Errorf("%q", r)
	}
	if r := righeTabella("------------------ ----------- ----\nSW-A-86.company.\nl.com              gi48        2\n", 1); len(r) != 1 || r[0][0] != "SW-A-86.company.l.com" {
		t.Errorf("%q", r)
	}
}

func TestAnnuncioMNDP(t *testing.T) {
	d := "\x00\x00\x00\x01" + "\x00\x01\x00\x06\x02\x00\x00\x00\x00\x4d" + "\x00\x05\x00\x02MK" + "\x00\x08\x00\x08MikroTik" + "\x00\x0c\x00\x06RB5009" + "\x00\x10\x00\x06ether1" + "\x00\x11\x00\x04\xc0\x00\x02\x4d"
	v, ok := annuncioMNDP([]byte(d))
	if !ok || !reflect.DeepEqual(v, Vicino{Nome: "MK", MAC: "02:00:00:00:00:4D", SuaPorta: "ether1", Indirizzo: "192.0.2.77", Modello: "MikroTik RB5009"}) {
		t.Errorf("%+v", v)
	}
	for i := range d { // tagliato in qualunque punto non deve rompersi; la richiesta di quattro zeri non è un annuncio
		annuncioMNDP([]byte(d[:i]))
	}
	if _, ok := annuncioMNDP(make([]byte, 4)); ok {
		t.Error("la richiesta presa per un annuncio")
	}
}

func TestProMax(t *testing.T) {
	t.Parallel()
	w, s := entra(t, &finto.Switch{ProMax: true})
	if s.Dialetto != ProMax || s.Nome != "SW-MAX" || s.Modello != "USW-Pro-Max-48-PoE" || s.Firmware != "7.6.11" || len(s.Porte) != 7 || s.Provato() || s.Sessione.Attiva {
		t.Fatalf("lettura: %+v", s)
	}
	// le porte della shell hanno un numero, quelle della configurazione un nome: la 4 è «tw1»
	if p := *s.porta("tw1"); p.Numero != 4 || !p.Accesa || p.Velocita != "2.5G" || p.VLAN != 5 || p.Descrizione != "ufficio" || !reflect.DeepEqual(p.Tagged, []int{2, 3, 4, 70}) {
		t.Errorf("tw1: %+v", p)
	}
	if p := s.porta("gi1"); p.Velocita != "100M" || p.VLAN != 70 || s.porta("gi2").Accesa || s.porta("gi2").Spenta || !s.porta("gi3").Spenta || s.porta("te2").Gruppo != "lag1" {
		t.Errorf("gi1: %+v", p)
	}
	if _, err := Comandi(s, Mirror{"te1", []string{"gi1"}}); err == nil {
		t.Error("una porta di un gruppo non può ricevere")
	}
	c, err := Comandi(s, Mirror{"te3", []string{"tw1", "gi3", "te2", "gi1", "gi2"}})
	if err != nil || !reflect.DeepEqual(c, []string{"no mirror session 1", "mirror session 1 destination interface te3", "mirror session 1 source interfaces gi1-3,tw1,te2 both"}) {
		t.Fatalf("%q %v", c, err)
	}
	e, err := w.Applica(s, Mirror{"te3", []string{"gi1", "gi2", "gi3", "tw1", "te2"}})
	if err != nil || !e.OK || e.Stato.Sessione.Destinazione != "te3" || len(e.Stato.Sessione.Sorgenti) != 5 {
		t.Fatalf("applica: %+v %v", e, err)
	}
	w.LeggiVicini(s, []Vicino{{Nome: "MK", MAC: "02:00:00:00:00:4D"}}, nil)
	if len(s.Vicini) != 4 || s.Vicini[0].Indirizzo != "192.0.2.21" || s.Vicini[1].Nome != "PC-PROVA" || s.Vicini[2].SuaPorta != "Port 5" || s.Vicini[3].Porta != "tw1" || !s.Fonti[1].Assente {
		t.Errorf("%+v %+v", s.Vicini, s.Fonti)
	}
}

func TestProMaxNonDiceRiuscito(t *testing.T) {
	t.Parallel()
	for _, f := range []*finto.Switch{{ProMax: true, Rifiuta: "gi1"}, {ProMax: true, Perde: "tw1"}} {
		w, s := entra(t, f)
		if e, err := w.Applica(s, Mirror{"te3", []string{"gi1", "tw1"}}); err != nil || e.OK || len(e.Problemi) == 0 {
			t.Errorf("%+v %v", e, err)
		}
	}
	// la forma di una sessione configurata è presa dai manuali: se è un'altra vale la running-config
	s := &Stato{}
	s.leggiConfigProMax("mirror session 1 destination interface te3\nmirror session 1 source interfaces gi1-3,te1 both\n")
	s.leggiSessioneProMax("Session 1 Configuration\nqualcosa di diverso\n")
	if !s.Sessione.Attiva || s.Sessione.Destinazione != "te3" || len(s.Sessione.Sorgenti) != 4 {
		t.Errorf("%+v", s.Sessione)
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
