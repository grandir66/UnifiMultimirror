// UnifiMultimirror: il mirror di più porte sugli switch UniFi, che il controller non prevede.
package main

import (
	"cmp"
	"crypto/rand"
	"crypto/subtle"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/grandir66/UnifiMultimirror/motore"
)

//go:embed web/index.html
var pagina []byte

var versione = "sviluppo"

func main() {
	log.SetFlags(0)
	arch, err := motore.NuovoArchivio()
	if err != nil {
		// cron può non avere HOME: per il controllo automatico basta una cartella dove segnare l'esito
		arch = motore.Archivio{File: filepath.Join(os.TempDir(), "unifimultimirror", "switch.json")}
	}
	if d := os.Getenv("UNIFIMULTIMIRROR_DATI"); d != "" {
		arch.File = filepath.Join(d, "switch.json")
	}
	apri, finestra := true, false
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "mantieni":
			os.Exit(mantieni(arch, os.Args[2:]))
		case "--versione":
			fmt.Println(versione)
			return
		case "--non-aprire":
			apri = false
		case "--finestra": // lo usa l'app per Mac
			apri, finestra = false, true
		default:
			log.Fatal("uso: unifimultimirror [--non-aprire | --versione | mantieni --switch <nome o indirizzo>]")
		}
	}
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		log.Fatal(err)
	}
	gettone := rand.Text()
	u := "http://" + l.Addr().String() + "/?g=" + gettone
	fmt.Println(u)
	if apri {
		c := "xdg-open"
		if runtime.GOOS == "darwin" {
			c = "open"
		}
		exec.Command(c, u).Start()
	}
	a := &app{arch: arch, pw: map[string]string{}, letti: map[string]*motore.Stato{}}
	go a.esci(finestra)
	log.Fatal((&http.Server{Handler: a.gestore(gettone), ReadHeaderTimeout: 10 * time.Second}).Serve(l))
}

// esci chiude il programma quando glielo chiedono o quando l'app che l'ha aperto non c'è più. Se sta scrivendo
// su uno switch prima finisce: a metà il mirror sarebbe già tolto e non ancora rimesso.
func (a *app) esci(finestra bool) {
	s := make(chan os.Signal, 1)
	signal.Notify(s, os.Interrupt, syscall.SIGTERM)
	padre := os.Getppid()
	for fatto := false; !fatto; {
		select {
		case <-s:
			fatto = true
		case <-time.After(2 * time.Second):
			fatto = finestra && os.Getppid() != padre
		}
	}
	a.scrive.Lock()
	os.Exit(0)
}

type app struct {
	sync.Mutex // elenco, password e letti
	scrive     sync.Mutex
	arch       motore.Archivio
	pw         map[string]string // password non salvate, finché l'app è aperta
	letti      map[string]*motore.Stato
}

type richiesta struct {
	Nome        string        `json:"nome"`
	Indirizzo   string        `json:"indirizzo"`
	Utente      string        `json:"utente"`
	Password    string        `json:"password"`
	Salva       bool          `json:"salva"`
	NuovaChiave bool          `json:"nuova_chiave"`
	Conferma    bool          `json:"conferma"` // scrivere anche su un modello mai provato
	Mirror      motore.Mirror `json:"mirror"`
	Minuti      int           `json:"minuti"`
	Voci        []motore.Voce `json:"voci"`
}

type rigaElenco struct {
	motore.Voce
	Salvata    bool       `json:"password_salvata"`
	Automatico automatico `json:"automatico"`
}

var errServePassword = errors.New("serve la password di questo switch")

func (a *app) gestore(gettone string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Cache-Control", "no-store")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		g := r.Header.Get("X-Gettone")
		if g == "" && r.URL.Path == "/" {
			g = r.URL.Query().Get("g")
		}
		casa, _, _ := net.SplitHostPort(r.Host)
		if casa != "127.0.0.1" || subtle.ConstantTimeCompare([]byte(g), []byte(gettone)) != 1 {
			http.Error(w, "Apri l'indirizzo completo scritto all'avvio.", http.StatusForbidden)
			return
		}
		if r.URL.Path == "/" && r.Method == http.MethodGet {
			h.Set("Content-Type", "text/html; charset=utf-8")
			w.Write(pagina)
			return
		}
		if r.Method != http.MethodPost {
			http.NotFound(w, r)
			return
		}
		var q richiesta
		var x any
		err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 2<<20)).Decode(&q)
		if err != nil {
			err = errors.New("richiesta non leggibile")
		} else {
			q.Indirizzo, q.Nome, q.Utente = strings.TrimSpace(q.Indirizzo), strings.TrimSpace(q.Nome), strings.TrimSpace(q.Utente)
			x, err = a.fai(strings.TrimPrefix(r.URL.Path, "/api/"), q)
		}
		h.Set("Content-Type", "application/json; charset=utf-8")
		if err != nil {
			cod := ""
			switch {
			case errors.Is(err, errServePassword), errors.Is(err, motore.ErrPassword):
				cod = "password"
			case errors.Is(err, motore.ErrImpronta):
				cod = "chiave"
			case errors.Is(err, motore.ErrModello):
				cod = "modello"
			}
			w.WriteHeader(http.StatusBadRequest)
			x = map[string]string{"errore": err.Error(), "codice": cod}
		}
		json.NewEncoder(w).Encode(x)
	})
}

func (a *app) fai(cosa string, q richiesta) (any, error) {
	switch cosa {
	case "elenco":
		return a.elenco()
	case "aggiungi":
		return a.aggiungi(q)
	case "togli":
		if err := programmaSpento(a.arch, q.Indirizzo); err != nil {
			return nil, err
		}
		return nil, a.cambia(func(v []motore.Voce) ([]motore.Voce, error) {
			return slices.DeleteFunc(v, func(x motore.Voce) bool {
				if x.Indirizzo != q.Indirizzo {
					return false
				}
				motore.TogliPassword(x.Indirizzo, x.Utente)
				a.arch.TogliControlli(x.Indirizzo)
				return true
			}), nil
		})
	case "leggi":
		return a.leggi(q)
	case "rapporto":
		return a.rapporto(q)
	case "comandi":
		a.Lock()
		s := a.letti[q.Indirizzo]
		a.Unlock()
		if s == nil {
			return nil, errors.New("prima leggi lo switch")
		}
		return motore.Comandi(s, q.Mirror)
	case "applica":
		return a.applica(q)
	case "config-salva":
		if q.Nome == "" {
			return nil, errors.New("dai un nome alla configurazione")
		}
		return nil, a.cambiaVoce(q.Indirizzo, func(v *motore.Voce) error {
			n := motore.Salvata{Nome: q.Nome, Mirror: q.Mirror, Quando: motore.Ora()}
			v.Configurazioni = append(slices.DeleteFunc(v.Configurazioni, func(c motore.Salvata) bool { return c.Nome == q.Nome }), n)
			return nil
		})
	case "config-togli":
		return nil, a.cambiaVoce(q.Indirizzo, func(v *motore.Voce) error {
			v.Configurazioni = slices.DeleteFunc(v.Configurazioni, func(c motore.Salvata) bool { return c.Nome == q.Nome })
			return nil
		})
	case "esporta":
		return a.esporta()
	case "importa":
		return a.importa(q.Voci)
	case "comando", "automatico", "prova-automatico":
		if !slices.Contains([]int{0, 5, 15, 30, 60}, q.Minuti) || q.Minuti == 0 && cosa == "comando" {
			return nil, errors.New("intervallo non previsto")
		}
		v, err := trovaVoce(a.arch, q.Indirizzo)
		if err != nil {
			return nil, err
		}
		if cosa == "comando" {
			return comandiPer(v, q.Minuti)
		}
		if cosa == "prova-automatico" {
			return provaAutomatico(a.arch, v.Indirizzo)
		}
		if q.Minuti > 0 {
			if v.Mirror == nil {
				return nil, errors.New("prima applica un mirror: il controllo automatico rimette quello")
			}
			if p, err := motore.Password(v.Indirizzo, v.Utente); err != nil || p == "" {
				return nil, errors.New("prima salva la password nel Portachiavi: premi «Modifica» accanto al nome dello switch")
			}
		}
		return nil, programma(a.arch, v.Indirizzo, q.Minuti)
	}
	return nil, errors.New("comando sconosciuto")
}

func programmaSpento(arch motore.Archivio, ind string) error {
	if runtime.GOOS != "darwin" {
		return nil
	}
	return programma(arch, ind, 0)
}

func (a *app) elenco() (any, error) {
	v, err := a.arch.Leggi()
	if err != nil {
		return nil, err
	}
	r := []rigaElenco{}
	for _, x := range v {
		p, _ := motore.Password(x.Indirizzo, x.Utente)
		r = append(r, rigaElenco{x, p != "", statoAutomatico(a.arch, x.Indirizzo)})
	}
	return map[string]any{"switch": r, "mac": runtime.GOOS == "darwin", "versione": versione}, nil
}

func (a *app) cambia(f func([]motore.Voce) ([]motore.Voce, error)) error {
	a.Lock()
	defer a.Unlock()
	v, err := a.arch.Leggi()
	if err == nil {
		v, err = f(v)
	}
	if err != nil {
		return err
	}
	return a.arch.Scrivi(v)
}

func (a *app) cambiaVoce(ind string, f func(*motore.Voce) error) error {
	return a.cambia(func(v []motore.Voce) ([]motore.Voce, error) {
		for i := range v {
			if v[i].Indirizzo == ind {
				return v, f(&v[i])
			}
		}
		return nil, errors.New("questo switch non è nell'elenco")
	})
}

// accesso prepara il collegamento con la password data, oppure con quella tenuta o salvata.
func (a *app) accesso(v motore.Voce, q richiesta) (r motore.Accesso, err error) {
	p := q.Password
	if p == "" {
		a.Lock()
		p = a.pw[v.Indirizzo]
		a.Unlock()
	}
	if p == "" {
		if p, err = motore.Password(v.Indirizzo, v.Utente); err != nil {
			return r, err
		}
	}
	if p == "" {
		return r, errServePassword
	}
	if q.NuovaChiave {
		v.Impronta = ""
	}
	return motore.Accesso{Indirizzo: v.Indirizzo, Utente: v.Utente, Password: p, Impronta: v.Impronta}, nil
}

// ricorda tiene la password che ha funzionato finché l'app è aperta, e dimentica quella rifiutata.
func (a *app) ricorda(x motore.Accesso, err error) {
	a.Lock()
	defer a.Unlock()
	if err == nil {
		a.pw[x.Indirizzo] = x.Password
	} else if errors.Is(err, motore.ErrPassword) {
		delete(a.pw, x.Indirizzo)
	}
}

func (a *app) apri(v motore.Voce, q richiesta) (*motore.Switch, error) {
	x, err := a.accesso(v, q)
	if err != nil {
		return nil, err
	}
	w, err := motore.Apri(x)
	a.ricorda(x, err)
	return w, err
}

type letto struct {
	Stato      *motore.Stato `json:"stato"`
	Differenze []string      `json:"differenze"` // rispetto all'ultimo mirror applicato
	Avviso     string        `json:"avviso"`
}

func (a *app) finisci(v motore.Voce, w *motore.Switch, q richiesta) (*letto, error) {
	r := &letto{}
	if q.Salva && q.Password != "" { // la password è giusta anche se poi la lettura non riesce
		if err := motore.SalvaPassword(v.Indirizzo, v.Utente, q.Password); err != nil {
			r.Avviso = err.Error()
		}
	}
	s, err := w.LeggiTutto()
	if err != nil {
		return nil, err
	}
	a.Lock()
	a.letti[v.Indirizzo] = s
	a.Unlock()
	r.Stato = s
	if v.Mirror != nil {
		r.Differenze = motore.Differenze(s, *v.Mirror)
	}
	return r, nil
}

func (a *app) aggiungi(q richiesta) (any, error) {
	if q.Indirizzo == "" || strings.ContainsAny(q.Indirizzo, " \"'\\/") {
		return nil, errors.New("indirizzo non valido")
	}
	if q.Utente == "" {
		q.Utente = "admin"
	}
	v := motore.Voce{}
	if x, err := trovaVoce(a.arch, q.Indirizzo); err == nil && x.Indirizzo == q.Indirizzo {
		v = x
	}
	v.Nome, v.Indirizzo, v.Utente = q.Nome, q.Indirizzo, q.Utente
	w, err := a.apri(v, q)
	if err != nil {
		return nil, err
	}
	defer w.Chiudi()
	r, err := a.finisci(v, w, q)
	if err != nil {
		return nil, err
	}
	v.Impronta = w.Impronta
	if v.Nome == "" {
		v.Nome = r.Stato.Nome
	}
	return r, a.cambia(func(e []motore.Voce) ([]motore.Voce, error) {
		for i := range e {
			if e[i].Indirizzo == v.Indirizzo {
				e[i] = v
				return e, nil
			}
		}
		return append(e, v), nil
	})
}

func (a *app) leggi(q richiesta) (any, error) {
	v, err := trovaVoce(a.arch, q.Indirizzo)
	if err != nil {
		return nil, err
	}
	w, err := a.apri(v, q)
	if err != nil {
		return nil, err
	}
	defer w.Chiudi()
	r, err := a.finisci(v, w, q)
	if err != nil {
		return nil, err
	}
	if v.Impronta != w.Impronta {
		err = a.cambiaVoce(v.Indirizzo, func(x *motore.Voce) error { x.Impronta = w.Impronta; return nil })
	}
	return r, err
}

func (a *app) applica(q richiesta) (any, error) {
	a.scrive.Lock()
	defer a.scrive.Unlock()
	libera, err := a.arch.Blocca(q.Indirizzo, time.Minute)
	if err != nil {
		return nil, err
	}
	defer libera()
	v, err := trovaVoce(a.arch, q.Indirizzo)
	if err != nil {
		return nil, err
	}
	w, err := a.apri(v, q)
	if err != nil {
		return nil, err
	}
	defer w.Chiudi()
	s, err := w.Leggi() // lo stato di adesso, non quello mostrato: può essere cambiato
	if err != nil {
		return nil, err
	}
	if !s.Provato() && v.Mirror == nil && !q.Conferma {
		return nil, fmt.Errorf("%w: %s", motore.ErrModello, cmp.Or(s.Modello, "sconosciuto"))
	}
	e, err := w.Applica(s, q.Mirror)
	if err != nil {
		return nil, err
	}
	a.Lock()
	if x := a.letti[v.Indirizzo]; x != nil { // scrivere un mirror non cambia chi è collegato
		e.Stato.Vicini, e.Stato.Fonti = x.Vicini, x.Fonti
	}
	a.letti[v.Indirizzo] = e.Stato
	a.Unlock()
	if !e.OK {
		return e, nil
	}
	return e, a.cambiaVoce(v.Indirizzo, func(x *motore.Voce) error {
		x.Mirror, x.Applicato = &q.Mirror, motore.Ora()
		return nil
	})
}

// esporta scrive l'elenco con le configurazioni in Documenti. Le password non ci sono.
func (a *app) esporta() (any, error) {
	v, err := a.arch.Leggi()
	if err != nil {
		return nil, err
	}
	d, err := documenti()
	if err != nil {
		return nil, err
	}
	f := filepath.Join(d, "UnifiMultimirror-"+time.Now().Format("20060102-150405")+".json")
	return map[string]string{"file": f}, motore.Archivio{File: f}.Scrivi(v)
}

func documenti() (string, error) {
	casa, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	d := filepath.Join(casa, "Documents")
	if _, err := os.Stat(d); err != nil {
		d = casa
	}
	return d, nil
}

// rapporto scrive in Documenti cosa risponde lo switch ai comandi di lettura. Vale anche per uno switch che non è
// ancora in elenco: è proprio quello che non si riesce ad aggiungere.
func (a *app) rapporto(q richiesta) (any, error) {
	v, err := trovaVoce(a.arch, q.Indirizzo)
	if err != nil {
		v = motore.Voce{Indirizzo: q.Indirizzo}
	}
	v.Utente = cmp.Or(q.Utente, v.Utente, "admin")
	x, err := a.accesso(v, q)
	if err != nil {
		return nil, err
	}
	t, err := motore.Rapporto(x)
	a.ricorda(x, err)
	if err != nil {
		return nil, err
	}
	d, err := documenti()
	if err != nil {
		return nil, err
	}
	ora := time.Now()
	f := filepath.Join(d, "UnifiMultimirror-rapporto-"+motore.NomeFile(v.Indirizzo)+"-"+ora.Format("20060102-150405")+".txt")
	testa := "Rapporto di lettura di UnifiMultimirror " + versione + ", " + ora.Format("02/01/2006 15:04") + "\nSwitch: " + v.Indirizzo +
		"\nSolo comandi di lettura. Password, chiavi e righe non riconosciute sono nascoste; nomi e indirizzi no.\n"
	return map[string]string{"file": f}, os.WriteFile(f, []byte(testa+t), 0o600)
}

// importa aggiunge ciò che manca e non tocca ciò che c'è: un nome già usato si importa con «(importata)».
func (a *app) importa(nuove []motore.Voce) (any, error) {
	if len(nuove) == 0 {
		return nil, errors.New("nel file non c'è nessuno switch")
	}
	sw, conf := 0, 0
	err := a.cambia(func(e []motore.Voce) ([]motore.Voce, error) {
		for _, n := range nuove {
			if n.Indirizzo == "" || n.Utente == "" {
				return nil, errors.New("il file non è un elenco di UnifiMultimirror")
			}
			i := slices.IndexFunc(e, func(v motore.Voce) bool { return v.Indirizzo == n.Indirizzo })
			if i < 0 {
				e, sw, conf = append(e, n), sw+1, conf+len(n.Configurazioni)
				continue
			}
			for _, c := range n.Configurazioni {
				j := slices.IndexFunc(e[i].Configurazioni, func(x motore.Salvata) bool { return x.Nome == c.Nome })
				if j >= 0 {
					if x := e[i].Configurazioni[j].Mirror; x.Destinazione == c.Mirror.Destinazione && slices.Equal(x.Sorgenti, c.Mirror.Sorgenti) {
						continue
					}
					c.Nome += " (importata)"
				}
				e[i].Configurazioni, conf = append(e[i].Configurazioni, c), conf+1
			}
		}
		return e, nil
	})
	return map[string]int{"switch": sw, "configurazioni": conf}, err
}
