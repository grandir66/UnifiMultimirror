package main

import (
	"fmt"
	"net/netip"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

var (
	reIP     = regexp.MustCompile(`\b\d{1,3}(?:\.\d{1,3}){3}\b`)
	reMAC    = regexp.MustCompile(`(?i)\b(?:[0-9a-f]{2}(?::[0-9a-f]{2}){5}|[0-9a-f]{2}(?:-[0-9a-f]{2}){5}|[0-9a-f]{4}(?:\.[0-9a-f]{4}){2})\b`)
	rePosta  = regexp.MustCompile(`(?i)\b[a-z0-9._%+-]+@[a-z0-9-]+(?:\.[a-z0-9-]+)*\.[a-z]{2,}\b`)
	reChiave = regexp.MustCompile(`-----BEGIN [A-Z ]*PRIVATE KEY-----`)
	// l'impronta della chiave di uno switch vero: 32 byte in base64
	reImpronta = regexp.MustCompile(`SHA256:[A-Za-z0-9+/]{43}`)
	// già guardati: l'indirizzo d'esempio della vecchia finestra in Python e la firma di uno strumento
	noti = []string{"192.168.1.1", "cursoragent@cursor.com"}
	// le reti degli esempi (RFC 5737)
	esempi = []netip.Prefix{netip.MustParsePrefix("192.0.2.0/24"), netip.MustParsePrefix("198.51.100.0/24"), netip.MustParsePrefix("203.0.113.0/24")}
)

// trovato è un dato che non va pubblicato. Il testo è già coperto: l'elenco può finire in un messaggio.
type trovato struct{ chiave, testo string }

type cerca struct{ parole []*regexp.Regexp }

// cercatore prepara la ricerca; le parole sotto i quattro caratteri darebbero solo falsi allarmi.
func cercatore(parole []string) cerca {
	var c cerca
	for _, p := range parole {
		if p = strings.TrimSpace(p); len(p) >= 4 {
			c.parole = append(c.parole, regexp.MustCompile(`(?i)(?:^|[^\pL\pN])`+regexp.QuoteMeta(p)+`(?:$|[^\pL\pN])`))
		}
	}
	return c
}

func ipInterno(s string) bool {
	a, err := netip.ParseAddr(s)
	if err != nil || slices.Contains(noti, s) || a.IsLoopback() || a.IsMulticast() || a.IsUnspecified() || strings.HasPrefix(s, "255.") {
		return false
	}
	for _, r := range esempi {
		if r.Contains(a) {
			return false
		}
	}
	return true
}

func macInterno(s string) bool {
	s = strings.ToLower(strings.NewReplacer(":", "", "-", "", ".", "").Replace(s))
	var primo int
	fmt.Sscanf(s[:2], "%x", &primo)
	// inventati: quelli delle prove e quelli che finiscono con 00:00:xx. Dispari: indirizzi di gruppo, uguali per tutti.
	return primo&1 == 0 && !strings.HasPrefix(s, "020000") && s[6:10] != "0000"
}

func postaInterna(s string) bool {
	d := strings.ToLower(s[strings.Index(s, "@")+1:])
	return d != "users.noreply.github.com" && !strings.HasPrefix(s, "noreply@") && !slices.Contains(noti, s) &&
		!strings.HasPrefix(d, "example.") && !strings.HasSuffix(d, ".example")
}

// riga dà i dati interni di una riga di testo.
func (c cerca) riga(r string) []trovato {
	var t []trovato
	for _, s := range reIP.FindAllString(r, -1) {
		if ipInterno(s) {
			t = append(t, trovato{s, "indirizzo IP " + s[:strings.Index(s, ".")] + ".…"})
		}
	}
	for _, s := range reMAC.FindAllString(r, -1) {
		if macInterno(s) {
			t = append(t, trovato{s, "indirizzo MAC " + s[:2] + "…"})
		}
	}
	for _, s := range rePosta.FindAllString(r, -1) {
		if postaInterna(s) {
			t = append(t, trovato{s, "indirizzo di posta " + s[:1] + "…"})
		}
	}
	if reChiave.MatchString(r) {
		t = append(t, trovato{"chiave", "chiave privata"})
	}
	for _, s := range reImpronta.FindAllString(r, -1) {
		t = append(t, trovato{s, "impronta della chiave di uno switch"})
	}
	for i, p := range c.parole {
		if p.MatchString(r) {
			t = append(t, trovato{p.String(), fmt.Sprintf("nome o parola privata n. %d", i+1)})
		}
	}
	return t
}

// raccolta tiene il primo posto di ogni dato e quante volte torna.
type raccolta struct {
	ordine []trovato
	dove   map[trovato]string
	volte  map[trovato]int
}

func (r *raccolta) metti(dove string, t []trovato) {
	if r.dove == nil {
		r.dove, r.volte = map[trovato]string{}, map[trovato]int{}
	}
	for _, x := range t {
		if r.volte[x]++; r.volte[x] == 1 {
			r.ordine, r.dove[x] = append(r.ordine, x), dove
		}
	}
}

func (r *raccolta) righe() []string {
	var s []string
	for _, x := range r.ordine {
		v := x.testo + " in " + r.dove[x]
		if n := r.volte[x]; n > 1 {
			v += fmt.Sprintf(" (%d volte)", n)
		}
		s = append(s, v)
	}
	return s
}

// file guarda i file che git segue e quelli nuovi non ignorati: sono quelli che il prossimo commit può pubblicare.
func (c cerca) file(dir string) Esito {
	s, err := comando(dir, "git", "ls-files", "-z", "--cached", "--others", "--exclude-standard")
	if err != nil {
		return Esito{Errore: err}
	}
	var r raccolta
	for _, f := range strings.Split(strings.TrimSuffix(s, "\x00"), "\x00") {
		r.metti("nome del file "+f, c.riga(f))
		b, err := os.ReadFile(filepath.Join(dir, f))
		if os.IsNotExist(err) { // cancellato ma non ancora nel commit
			continue
		}
		if err != nil {
			return Esito{Anomalie: r.righe(), Errore: err}
		}
		if strings.Contains(string(b), "\x00") {
			continue
		}
		for i, t := range strings.Split(string(b), "\n") {
			r.metti(fmt.Sprintf("%s:%d", f, i+1), c.riga(t))
		}
	}
	return Esito{Anomalie: r.righe()}
}

// storia guarda autori, messaggi e righe aggiunte o tolte in tutti i commit: un dato cancellato oggi si legge ancora lì.
func (c cerca) storia(dir string) Esito {
	if s, err := comando(dir, "git", "rev-parse", "--is-shallow-repository"); err != nil {
		return Esito{Errore: err}
	} else if strings.TrimSpace(s) == "true" {
		return Esito{Errore: fmt.Errorf("la copia ha solo una parte della storia: serve «git fetch --unshallow»")}
	}
	s, err := comando(dir, "git", "log", "--all", "-p", "--no-color", "--no-ext-diff", "--no-textconv", "--diff-merges=first-parent",
		"--format=%x00%h%n%an <%ae>%n%cn <%ce>%n%B")
	if err != nil {
		return Esito{Errore: err}
	}
	var r raccolta
	for _, commit := range strings.Split(s, "\x00")[1:] {
		id, resto, _ := strings.Cut(commit, "\n")
		for _, t := range strings.Split(resto, "\n") {
			r.metti("commit "+id, c.riga(t))
		}
	}
	return Esito{Anomalie: r.righe()}
}

// ignorati trova i file che .gitignore esclude ma che git segue lo stesso.
func ignorati(dir string) Esito {
	s, err := comando(dir, "git", "ls-files", "-ciz", "--exclude-standard")
	var e Esito
	e.Errore = err
	for _, f := range strings.FieldsFunc(s, func(c rune) bool { return c == 0 }) {
		e.Anomalie = append(e.Anomalie, f+" è in .gitignore ma viene pubblicato lo stesso")
	}
	return e
}

// allineato confronta la copia con main su GitHub. Due storie separate sono il caso pericoloso: un push riporterebbe quella vecchia.
func allineato(dir string) Esito {
	s, err := comando(dir, "git", "ls-remote", "origin", "refs/heads/main")
	if err != nil {
		return Esito{Errore: err}
	}
	id, _, _ := strings.Cut(s, "\t")
	if id == "" {
		return Esito{Errore: fmt.Errorf("su GitHub non c'è il ramo main")}
	}
	if _, err := comando(dir, "git", "cat-file", "-e", id+"^{commit}"); err != nil {
		return Esito{Anomalie: []string{"main su GitHub ha un commit che qui manca: prima di ogni push serve «git fetch», poi ripeti il controllo"}}
	}
	n, err := comando(dir, "git", "rev-list", "--left-right", "--count", "HEAD..."+id)
	if err != nil {
		return Esito{Errore: err}
	}
	var avanti, indietro int
	fmt.Sscan(n, &avanti, &indietro)
	switch {
	case avanti > 0 && indietro > 0:
		return Esito{Anomalie: []string{fmt.Sprintf("le due storie si sono separate (%d commit solo qui, %d solo su GitHub): non fare push", avanti, indietro)}}
	case indietro > 0:
		return Esito{Avvisi: []string{fmt.Sprintf("la copia è indietro di %d commit", indietro)}}
	case avanti > 0:
		return Esito{Avvisi: []string{fmt.Sprintf("%d commit non ancora su GitHub", avanti)}}
	}
	return Esito{}
}

// versione controlla che il changelog parli della versione scritta in VERSIONE.
func versione(dir string) Esito {
	v, err := os.ReadFile(filepath.Join(dir, "VERSIONE"))
	if err != nil {
		return Esito{Errore: err}
	}
	c, err := os.ReadFile(filepath.Join(dir, "CHANGELOG.md"))
	if err != nil {
		return Esito{Errore: err}
	}
	n := strings.TrimSpace(string(v))
	if !regexp.MustCompile(`(^|[^\d.])` + regexp.QuoteMeta(n) + `($|[^\d.]|\.(?:\D|$))`).Match(c) {
		return Esito{Anomalie: []string{"il changelog non nomina la versione " + n}}
	}
	return Esito{}
}
