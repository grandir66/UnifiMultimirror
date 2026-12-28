package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// I dati «interni» delle prove sono inventati e spezzati, così il controllo sul repository non si ferma su questo file.
const (
	ipFinto    = "10.20." + "30.40"
	macFinto   = "74:ac:b9:" + "12:34:56"
	postaFinta = "persona" + "@posta-inventata.it"
)

func git(t *testing.T, dir string, arg ...string) {
	t.Helper()
	arg = append([]string{"-c", "user.name=prova", "-c", "user.email=prova@example.com", "-c", "commit.gpgsign=false", "-c", "init.defaultBranch=main"}, arg...)
	if s, err := comando(dir, "git", arg...); err != nil {
		t.Fatal(s, err)
	}
}

func scrivi(t *testing.T, dir, nome, testo string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, nome), []byte(testo), 0o600); err != nil {
		t.Fatal(err)
	}
}

func commit(t *testing.T, dir, nome, testo string) {
	t.Helper()
	scrivi(t, dir, nome, testo)
	git(t, dir, "add", "-f", ".")
	git(t, dir, "commit", "-qm", "prova")
}

func TestRiga(t *testing.T) {
	c := cercatore([]string{"SW-INVENTATO", "x", ""})
	for r, n := range map[string]int{
		"ip " + ipFinto + ":22":                                 1,
		"mac " + macFinto:                                       1,
		"mac " + strings.ReplaceAll(macFinto, ":", "-"):         1,
		"mac 74ac.b9" + "12.3456":                               1,
		"scrivi a " + postaFinta:                                1,
		"-----BEGIN OPENSSH " + "PRIVATE KEY-----":              1,
		"SHA256:" + strings.Repeat("a", 43):                     1,
		"collegato a sw-inventato.":                             1,
		"SW-INVENTATO2 è un altro":                              0,
		"192.0.2.10 198.51.100.7 203.0.113.1 127.0.0.1":         0,
		"255.255.255.0 0.0.0.0 239.1.1.1 192.168.1.1":           0,
		"02:00:00:00:00:4D 01:00:5e:12:34:56 08:00:0F:00:00:01": 0,
		"prova@example.com 1+a@users.noreply.github.com":        0,
		"versione 7.1.26, SHA256:altra, porta 0/3":              0,
	} {
		if v := c.riga(r); len(v) != n {
			t.Errorf("%q: %d dati, attesi %d", r, len(v), n)
		}
	}
	for _, v := range c.riga(ipFinto + " " + macFinto + " " + postaFinta + " SW-INVENTATO") {
		if strings.Contains(v.testo, v.chiave) || strings.Contains(v.testo, "INVENTATO") {
			t.Errorf("il dato si legge per intero: %s", v.testo)
		}
	}
}

func TestFileEStoria(t *testing.T) {
	d := t.TempDir()
	git(t, d, "init", "-q")
	commit(t, d, "note.txt", "uno\n"+ipFinto+"\n")
	c := cercatore(nil)
	if e := c.file(d); e.Errore != nil || len(e.Anomalie) != 1 || !strings.HasSuffix(e.Anomalie[0], "in note.txt:2") {
		t.Errorf("%+v", e)
	}
	// tolto oggi, si legge ancora nella storia
	commit(t, d, "note.txt", "uno\n")
	if e := c.file(d); e.Errore != nil || e.Anomalie != nil {
		t.Errorf("%+v", e)
	}
	if e := c.storia(d); e.Errore != nil || len(e.Anomalie) != 1 || !strings.Contains(e.Anomalie[0], "(2 volte)") {
		t.Errorf("%+v", e)
	}
	// un file nuovo conta prima del commit, uno ignorato no
	scrivi(t, d, ".gitignore", "TASKS.md\n")
	scrivi(t, d, "TASKS.md", ipFinto)
	if e := c.file(d); e.Errore != nil || e.Anomalie != nil || ignorati(d).Anomalie != nil {
		t.Errorf("%+v", e)
	}
	scrivi(t, d, "nuovo.txt", macFinto)
	if e := c.file(d); len(e.Anomalie) != 1 {
		t.Errorf("%+v", e)
	}
	commit(t, d, "altro.txt", "")
	if e := ignorati(d); len(e.Anomalie) != 1 || !strings.HasPrefix(e.Anomalie[0], "TASKS.md ") {
		t.Errorf("%+v", e)
	}
}

func TestAllineato(t *testing.T) {
	base := t.TempDir()
	su, qui := filepath.Join(base, "su"), filepath.Join(base, "qui")
	git(t, base, "init", "-q", su)
	commit(t, su, "a", "1")
	git(t, base, "clone", "-q", su, qui)
	if e := allineato(qui); e.Errore != nil || e.Anomalie != nil || e.Avvisi != nil {
		t.Errorf("uguali: %+v", e)
	}
	commit(t, qui, "b", "1")
	if e := allineato(qui); len(e.Avvisi) != 1 || e.Anomalie != nil {
		t.Errorf("avanti: %+v", e)
	}
	// la storia su GitHub viene riscritta, la copia tiene quella vecchia
	git(t, su, "commit", "-q", "--amend", "-m", "riscritta")
	if e := allineato(qui); len(e.Anomalie) != 1 {
		t.Errorf("commit sconosciuto: %+v", e)
	}
	git(t, qui, "fetch", "-q")
	if e := allineato(qui); len(e.Anomalie) != 1 || !strings.Contains(e.Anomalie[0], "non fare push") {
		t.Errorf("separate: %+v", e)
	}
	git(t, qui, "remote", "set-url", "origin", filepath.Join(base, "manca"))
	if e := allineato(qui); e.Errore == nil {
		t.Error("senza GitHub il controllo non è fatto")
	}
}

func TestVersione(t *testing.T) {
	d := t.TempDir()
	scrivi(t, d, "VERSIONE", "0.5.1\n")
	for testo, n := range map[string]int{"- novità (0.5.1, 28/12)": 0, "arriva la 0.5.1.": 0, "0.5.0 e 0.5.12": 1} {
		scrivi(t, d, "CHANGELOG.md", testo)
		if e := versione(d); e.Errore != nil || len(e.Anomalie) != n {
			t.Errorf("%q: %+v", testo, e)
		}
	}
}

func TestModuli(t *testing.T) {
	e := leggiModuli(strings.NewReader(`{"Path":"a","Version":"v1.0.0","Update":{"Version":"v1.1.0"}}
{"Path":"b","Version":"v1.0.0","Retracted":["rotto"],"Deprecated":"usa c"}
{"Path":"d","Version":"v1.0.0","Replace":{"Path":"../d"}}`))
	if e.Errore != nil || len(e.Avvisi) != 1 || len(e.Anomalie) != 3 {
		t.Errorf("%+v", e)
	}
}

func TestVulnerabilita(t *testing.T) {
	e := leggiVulnerabilita(strings.NewReader(`{"config":{"scanner_name":"govulncheck"}}
{"osv":{"id":"GO-1","summary":"usata"}} {"osv":{"id":"GO-2","summary":"solo presente"}}
{"finding":{"osv":"GO-1","fixed_version":"v0.9.0","trace":[{"module":"m","version":"v0.8.0"}]}}
{"finding":{"osv":"GO-1","fixed_version":"v0.9.0","trace":[{"module":"m","version":"v0.8.0","function":"F"}]}}
{"finding":{"osv":"GO-2","trace":[{"module":"stdlib","version":"v1.27.0"}]}}`))
	if e.Errore != nil || len(e.Anomalie) != 1 || !strings.Contains(e.Anomalie[0], "GO-1 in m v0.8.0: usata (corretta dalla v0.9.0)") ||
		len(e.Avvisi) != 1 || !strings.Contains(e.Avvisi[0], "GO-2 in Go") {
		t.Errorf("%+v", e)
	}
	if e := leggiVulnerabilita(strings.NewReader("")); e.Errore == nil {
		t.Error("una risposta vuota non è «a posto»")
	}
}

func TestStampa(t *testing.T) {
	c := []controllo{{nome: "uno"}, {nome: "due"}}
	for _, p := range []struct {
		e      []Esito
		codice int
		parola string
	}{
		{[]Esito{{}, {}}, 0, "A POSTO"},
		{[]Esito{{Avvisi: []string{"a"}}, {}}, 0, "AVVISO"},
		{[]Esito{{Errore: errors.New("rete")}, {}}, 2, "NON CONTROLLATO"},
		{[]Esito{{Errore: errors.New("rete")}, {Anomalie: []string{"a"}}}, 1, "ANOMALIA"},
	} {
		var s strings.Builder
		if v := stampa(&s, c, p.e); v != p.codice || !strings.Contains(s.String(), p.parola) {
			t.Errorf("%d, atteso %d\n%s", v, p.codice, &s)
		}
	}
}
