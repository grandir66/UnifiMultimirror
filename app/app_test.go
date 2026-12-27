package main

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/grandir66/UnifiMultimirror/internal/finto"
	"github.com/grandir66/UnifiMultimirror/motore"
)

func init() {
	motore.Annunci = func() ([]motore.Vicino, error) { return nil, errors.New("niente rete nelle prove") }
}

func nuova(t *testing.T) *app {
	return &app{arch: motore.Archivio{File: filepath.Join(t.TempDir(), "switch.json")}, pw: map[string]string{}, letti: map[string]*motore.Stato{}}
}

func fai(t *testing.T, a *app, cosa string, q richiesta) any {
	t.Helper()
	x, err := a.fai(cosa, q)
	if err != nil {
		t.Fatalf("%s: %v", cosa, err)
	}
	return x
}

func TestGiroCompleto(t *testing.T) {
	t.Parallel()
	f := &finto.Switch{}
	ind, chiudi := f.Avvia()
	defer chiudi()
	a := nuova(t)
	fai(t, a, "aggiungi", richiesta{Indirizzo: ind, Password: "giusta"})
	m := motore.Mirror{Destinazione: "0/3", Sorgenti: []string{"0/8", "3/1"}}
	if e := fai(t, a, "applica", richiesta{Indirizzo: ind, Mirror: m}).(*motore.Esito); !e.OK || len(e.Stato.Vicini) != 3 { // i vicini letti prima restano
		t.Fatalf("%+v", e)
	}
	fai(t, a, "config-salva", richiesta{Indirizzo: ind, Nome: "Una", Mirror: m})
	fai(t, a, "config-salva", richiesta{Indirizzo: ind, Nome: "Una", Mirror: m}) // stesso nome: sostituisce
	v, err := trovaVoce(a.arch, "SW-PROVA")
	if err != nil || v.Mirror == nil || len(v.Configurazioni) != 1 || v.Impronta == "" {
		t.Fatalf("%+v %v", v, err)
	}
	// un'applicazione non riuscita non diventa «ultima applicata»
	f.Lock()
	f.Perde = "0/9"
	f.Unlock()
	if e := fai(t, a, "applica", richiesta{Indirizzo: ind, Mirror: motore.Mirror{Destinazione: "0/3", Sorgenti: []string{"0/9"}}}).(*motore.Esito); e.OK {
		t.Error("doveva fallire")
	}
	if v, _ := trovaVoce(a.arch, ind); len(v.Mirror.Sorgenti) != 2 {
		t.Errorf("ultima applicata: %+v", v.Mirror)
	}

	b := nuova(t)
	voci, _ := a.arch.Leggi()
	fai(t, b, "importa", richiesta{Voci: voci})
	voci[0].Configurazioni[0].Mirror.Sorgenti = []string{"0/8"}
	if x := fai(t, b, "importa", richiesta{Voci: voci}).(map[string]int); x["switch"] != 0 || x["configurazioni"] != 1 {
		t.Errorf("importa: %v", x)
	}
	if v, _ := trovaVoce(b.arch, ind); len(v.Configurazioni) != 2 || v.Configurazioni[1].Nome != "Una (importata)" {
		t.Errorf("importa: %+v", v.Configurazioni)
	}
}

func TestModelloMaiProvato(t *testing.T) {
	t.Parallel()
	f := &finto.Switch{Enterprise: true}
	ind, chiudi := f.Avvia()
	defer chiudi()
	a := nuova(t)
	fai(t, a, "aggiungi", richiesta{Indirizzo: ind, Password: "giusta"})
	q := richiesta{Indirizzo: ind, Mirror: motore.Mirror{Destinazione: "tw8", Sorgenti: []string{"te2"}}}
	if _, err := a.fai("applica", q); !errors.Is(err, motore.ErrModello) || f.Dest != "" {
		t.Fatalf("doveva fermarsi: %v, %q", err, f.Dest)
	}
	q.Conferma = true
	if e := fai(t, a, "applica", q).(*motore.Esito); !e.OK {
		t.Fatalf("%+v", e)
	}
	q.Conferma = false // su questo switch ormai è riuscito
	if e := fai(t, a, "applica", q).(*motore.Esito); !e.OK {
		t.Fatalf("%+v", e)
	}
}

func TestMantieni(t *testing.T) {
	t.Parallel()
	f := &finto.Switch{}
	ind, chiudi := f.Avvia()
	defer chiudi()
	arch := nuova(t).arch
	pw := filepath.Join(t.TempDir(), "pw")
	os.WriteFile(pw, []byte("giusta\n"), 0o600)
	args := []string{"--indirizzo", ind, "--destinazione", "0/3", "--sorgenti", "0/8,3/1", "--password-file", pw}
	prova := func(esito string, uscita int) {
		t.Helper()
		if n := mantieni(arch, args); n != uscita || arch.Controlli(ind)[0].Esito != esito {
			t.Fatalf("uscita %d, %+v", n, arch.Controlli(ind))
		}
	}
	prova("rimesso", 0) // non c'era
	prova("a posto", 0) // c'è: non scrive
	f.Lock()
	f.Dest, f.Src, f.Attiva = "", nil, false // il controller lo cancella
	f.Unlock()
	prova("rimesso", 0)
	if !slices.Equal(f.Src, []string{"0/8", "3/1"}) {
		t.Error(f.Src)
	}
	os.WriteFile(pw, []byte("sbagliata"), 0o600)
	prova("errore", 1)
	if n := mantieni(arch, args[:4]); n != 2 {
		t.Errorf("comando incompleto: %d", n)
	}
}

func TestComandiEProgrammazione(t *testing.T) {
	v := motore.Voce{Nome: "x", Indirizzo: "192.0.2.10", Utente: "admin", Impronta: "SHA256:ab+/c", Mirror: &motore.Mirror{Destinazione: "0/3", Sorgenti: []string{"0/8", "3/1"}}}
	c, err := comandiPer(v, 15)
	if err != nil || !strings.HasPrefix(c.Cron, "*/15 * * * * root /usr/local/bin/unifimultimirror mantieni ") || !strings.Contains(c.Linux, "--sorgenti 0/8,3/1 ") {
		t.Errorf("%+v %v", c, err)
	}
	if x := virgolette("a'; rm b"); x != `'a'\''; rm b'` {
		t.Error(x)
	}
	if p := string(plist("192.0.2.10", "/A & B/engine", "/r", 15)); !strings.Contains(p, "/A &amp; B/engine") || reMinuti.FindStringSubmatch(p)[1] != "900" {
		t.Error(p)
	}
}

func TestSoloColGettone(t *testing.T) {
	h := nuova(t).gestore("segreto")
	for _, x := range []struct {
		host, gettone string
		cod           int
	}{{"127.0.0.1:1", "segreto", 200}, {"127.0.0.1:1", "", 403}, {"altro.example:1", "segreto", 403}} {
		r := httptest.NewRequest(http.MethodPost, "/api/elenco", strings.NewReader("{}"))
		r.Host = x.host
		r.Header.Set("X-Gettone", x.gettone)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != x.cod {
			t.Errorf("%+v: %d", x, w.Code)
		}
	}
}
