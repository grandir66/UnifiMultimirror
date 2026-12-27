package motore

import (
	"errors"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/grandir66/UnifiMultimirror/internal/finto"
)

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
	for _, si := range []string{"interface 0/8", "description 'verso Magazzino'", "username ‹riga nascosta›", "monitor session 1 source interface 0/8", "3/1  ch1", "provato: true", "Mirror: 0/3 ← 0/8"} {
		if !strings.Contains(r, si) {
			t.Errorf("nel rapporto manca %q\n%s", si, r)
		}
	}
	// uno switch senza riga di comando: è il caso per cui il rapporto serve
	if r = leggi(&finto.Switch{SenzaCLI: true}); !strings.Contains(r, "-ash: cli: not found") || !strings.Contains(r, "non si riconosce nessuna porta") {
		t.Error(r)
	}
	if _, s := entra(t, &finto.Switch{Enterprise: true}); s.Provato() {
		t.Error("l'Enterprise non è ancora provato")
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
