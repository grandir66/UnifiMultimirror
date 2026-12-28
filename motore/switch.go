package motore

import (
	"errors"
	"fmt"
	"io"
	"net"
	"regexp"
	"slices"
	"strings"
	"time"

	"golang.org/x/crypto/ssh"
)

// Accesso dice come entrare in uno switch.
type Accesso struct {
	Indirizzo string // «192.0.2.10» oppure «192.0.2.10:22»
	Utente    string
	Password  string
	Impronta  string // chiave dello switch vista la prima volta; vuota al primo collegamento
}

// ErrPassword: lo switch risponde ma rifiuta utente o password.
var ErrPassword = errors.New("lo switch rifiuta utente o password")

// ErrImpronta: a quell'indirizzo risponde un apparato con una chiave diversa da quella salvata.
var ErrImpronta = errors.New("la chiave dello switch è cambiata")

// Switch è un collegamento aperto. Si usa da una sola richiesta alla volta.
type Switch struct {
	Impronta string
	client   *ssh.Client
	in       io.WriteCloser
	dati     chan []byte
	quiete   time.Duration                             // silenzio dopo il quale si guarda se è arrivato il prompt
	proMax   bool                                      // riga di comando dei Pro Max: vedi apriRiga
	traccia  func(comando, risposta string, err error) // le risposte sui vicini, per il rapporto
}

// Apri entra nello switch e si ferma nella riga di comando con i permessi per configurare.
func Apri(a Accesso) (*Switch, error) {
	w, err := collega(a)
	if err != nil {
		return nil, err
	}
	if err := w.apriRiga(); err != nil {
		w.Chiudi()
		return nil, err
	}
	return w, nil
}

// collega entra nello switch senza aprire ancora il terminale.
func collega(a Accesso) (*Switch, error) {
	ind := a.Indirizzo
	if _, _, err := net.SplitHostPort(ind); err != nil {
		ind = net.JoinHostPort(ind, "22")
	}
	w := &Switch{dati: make(chan []byte, 256), quiete: 250 * time.Millisecond}
	cambiata := false
	c, err := ssh.Dial("tcp", ind, &ssh.ClientConfig{
		User: a.Utente,
		// Solo la password: con chiavi e agente lo switch chiude prima di arrivarci (19/11/2026).
		Auth:    []ssh.AuthMethod{ssh.Password(a.Password)},
		Timeout: 10 * time.Second,
		HostKeyCallback: func(_ string, _ net.Addr, k ssh.PublicKey) error {
			w.Impronta = ssh.FingerprintSHA256(k)
			if a.Impronta != "" && a.Impronta != w.Impronta {
				cambiata = true
				return ErrImpronta
			}
			return nil
		},
	})
	if cambiata {
		return nil, ErrImpronta
	}
	if err != nil {
		if strings.Contains(err.Error(), "unable to authenticate") {
			return nil, ErrPassword
		}
		return nil, fmt.Errorf("collegamento a %s non riuscito: %w", ind, err)
	}
	w.client = c
	return w, nil
}

// apriTerminale apre la shell e dà ciò che lo switch scrive per primo.
func (w *Switch) apriTerminale() (string, error) {
	s, err := w.client.NewSession()
	if err != nil {
		return "", err
	}
	if err = s.RequestPty("vt100", 24, 80, ssh.TerminalModes{}); err != nil {
		return "", err
	}
	if w.in, err = s.StdinPipe(); err != nil {
		return "", err
	}
	out, err := s.StdoutPipe()
	if err != nil {
		return "", err
	}
	if err = s.Shell(); err != nil {
		return "", err
	}
	go func() {
		defer close(w.dati)
		for {
			b := make([]byte, 32<<10)
			n, err := out.Read(b)
			if n > 0 {
				w.dati <- b[:n]
			}
			if err != nil {
				return
			}
		}
	}()
	r, err := w.aspetta(10 * time.Second)
	if err != nil {
		return r, fmt.Errorf("lo switch non mostra la riga di comando: %w", err)
	}
	return r, nil
}

func (w *Switch) apriRiga() error {
	if _, err := w.apriTerminale(); err != nil {
		return err
	}
	// Sull'Enterprise «cli» può non esistere: conta solo che dopo «enable» il prompt finisca con «#».
	var r string
	for _, c := range []string{"cli", "enable"} {
		var err error
		if r, err = w.comando(c, 10*time.Second); err != nil {
			return err
		}
	}
	// I Pro Max hanno una terza riga di comando, in cui si è già dove porta «enable». Alla fine della prima pagina
	// si ferma e non basta lo spazio (28/12/2026): si chiede di non dividere in pagine.
	if w.proMax = strings.Contains(r, "Unknown command"); w.proMax {
		if _, err := w.comando("terminal length 0", 10*time.Second); err != nil {
			return err
		}
	}
	if !strings.HasSuffix(strings.TrimSpace(r), "#") {
		return errors.New("lo switch non dà i permessi per configurare (comando «enable»)")
	}
	return nil
}

// Chiudi lascia lo switch.
func (w *Switch) Chiudi() {
	if w.client != nil {
		w.client.Close()
	}
}

var (
	reANSI   = regexp.MustCompile(`\x1b\[[0-9;?]*[A-Za-z]`)
	rePagina = regexp.MustCompile(`(?i)--more--(?: or \(q\)uit)?|more: <space>[^\r\n]*(?:<return>)?`)
	rePrompt = regexp.MustCompile(`^\S.*[#>]$`)
)

// aspetta raccoglie ciò che scrive lo switch fino al prompt, girando le pagine lunghe. Se il prompt non
// arriva è un errore: una risposta a metà non si prende mai per buona.
func (w *Switch) aspetta(max time.Duration) (string, error) {
	var b []byte
	visto := 0 // fin qui le pagine sono già state girate
	var girata time.Time
	invii := 0
	fine := time.After(max)
	for {
		select {
		case d, ok := <-w.dati:
			if !ok {
				return pulisci(b), errors.New("lo switch ha chiuso il collegamento")
			}
			b = append(b, d...)
		case <-time.After(w.quiete):
			coda := reANSI.ReplaceAllString(string(b[visto:]), "")
			if rePagina.MatchString(coda) {
				visto, girata, invii = len(b), time.Now(), 0
				if _, err := io.WriteString(w.in, " "); err != nil {
					return pulisci(b), err
				}
				continue
			}
			if w.proMax && strings.TrimSpace(coda) == "" && !girata.IsZero() && invii == 0 && time.Since(girata) > 2*time.Second {
				invii++ // lo spazio non è bastato: serve anche Invio
				if _, err := io.WriteString(w.in, "\n"); err != nil {
					return pulisci(b), err
				}
				continue
			}
			ultima := coda[strings.LastIndexAny(coda, "\r\n")+1:]
			if rePrompt.MatchString(strings.TrimRight(ultima, " ")) {
				return pulisci(b), nil
			}
		case <-fine:
			coda := strings.TrimSpace(string(b[strings.LastIndex(string(b), "\n")+1:]))
			if coda == "" || len(coda) > 80 || reSegreto.MatchString(coda) {
				return pulisci(b), errors.New("lo switch non ha finito di rispondere in tempo")
			}
			return pulisci(b), fmt.Errorf("lo switch non ha finito di rispondere in tempo, si è fermato a %q", coda)
		}
	}
}

// pulisci toglie colori, scritte di fine pagina e ciò che il ritorno a capo riscrive sulla stessa riga.
func pulisci(b []byte) string {
	t := rePagina.ReplaceAllString(reANSI.ReplaceAllString(string(b), ""), "\r")
	righe := strings.Split(t, "\n")
	for i, r := range righe {
		r = strings.TrimRight(r, "\r")
		righe[i] = r[strings.LastIndex(r, "\r")+1:]
	}
	return strings.Join(righe, "\n")
}

func (w *Switch) comando(c string, max time.Duration) (string, error) {
	if _, err := io.WriteString(w.in, c+"\n"); err != nil {
		return "", fmt.Errorf("«%s» non inviato: %w", c, err)
	}
	r, err := w.aspetta(max)
	if err != nil {
		return r, fmt.Errorf("«%s»: %w", c, err)
	}
	return r, nil
}

// Leggi rilegge dallo switch porte, gruppi e mirror.
func (w *Switch) Leggi() (*Stato, error) {
	conf, err := w.comando("show running-config", 60*time.Second)
	if err != nil {
		return nil, err
	}
	s := &Stato{Dialetto: rileva(conf)}
	if s.Dialetto == Enterprise {
		s.leggiConfigEnterprise(conf)
		st, err := w.comando("show interface status", 20*time.Second)
		if err != nil {
			return nil, err
		}
		s.leggiStatoEnterprise(st)
		se, err := w.comando("show monitor session 1", 10*time.Second)
		if err != nil {
			return nil, err
		}
		s.leggiSessioneEnterprise(se)
	} else {
		s.leggiConfigEdge(conf)
		st, err := w.comando("show interfaces status all", 20*time.Second)
		if err != nil {
			return nil, err
		}
		s.leggiStatoEdge(st)
		gr, err := w.comando("show port-channel brief", 15*time.Second)
		if err != nil {
			return nil, err
		}
		s.leggiGruppi(gr)
	}
	if len(s.Porte) == 0 {
		return nil, errors.New("lo switch risponde ma non si riconosce nessuna porta")
	}
	slices.SortFunc(s.Porte, func(a, b *Porta) int {
		x, y := chiavePorta(a.ID)
		z, k := chiavePorta(b.ID)
		if x != z {
			return x - z
		}
		return y - k
	})
	return s, nil
}

// Esito dice com'è andata un'applicazione, con ciò che si è riletto dallo switch.
type Esito struct {
	OK        bool     `json:"ok"`
	Problemi  []string `json:"problemi"`  // cosa non torna, da mostrare
	Rifiutati []string `json:"rifiutati"` // comandi rifiutati, con la risposta
	Stato     *Stato   `json:"stato"`     // riletto dopo; assente se la rilettura non è riuscita
}

var reErrore = regexp.MustCompile(`(?i)^\^|^% |invalid input|error|failed|incomplete command|unrecognized command|not allowed`)

func rifiuto(risposta, comando string) string {
	for i, r := range strings.Split(risposta, "\n") {
		r = strings.TrimSpace(r)
		// la prima riga è l'eco del comando, l'ultima è il prompt
		if i == 0 && strings.HasSuffix(r, comando) || rePrompt.MatchString(r) || r == "^" {
			continue
		}
		if reErrore.MatchString(r) {
			return r
		}
	}
	return ""
}

// Applica scrive il mirror m partendo dallo stato s, poi rilegge lo switch. È riuscito solo se ciò che si
// rilegge è ciò che si voleva. Un errore vuol dire che non si sa com'è rimasto lo switch.
func (w *Switch) Applica(s *Stato, m Mirror) (*Esito, error) {
	comandi, err := Comandi(s, m)
	if err != nil {
		return nil, err
	}
	r, err := w.comando("configure", 10*time.Second)
	if err != nil {
		return nil, err
	}
	if !strings.Contains(strings.ToLower(r[strings.LastIndex(r, "\n")+1:]), "(config") {
		return nil, errors.New("lo switch non è entrato in configurazione: non è stato cambiato niente")
	}
	e := &Esito{}
	for _, c := range comandi {
		r, err := w.comando(c, 15*time.Second)
		if err != nil {
			return nil, fmt.Errorf("interrotto a metà, il mirror può essere incompleto: %w", err)
		}
		// Togliere una sessione che non c'era può dare errore: se resta qualcosa di troppo lo dice la rilettura.
		if x := rifiuto(r, c); x != "" && !strings.HasPrefix(c, "no ") {
			e.Rifiutati = append(e.Rifiutati, c+": "+x)
		}
	}
	fuori := "exit"
	if s.Dialetto == Enterprise {
		fuori = "end"
	}
	if _, err := w.comando(fuori, 10*time.Second); err != nil {
		return nil, fmt.Errorf("comandi inviati, ma non riletti: %w", err)
	}
	if e.Stato, err = w.Leggi(); err != nil {
		return nil, fmt.Errorf("comandi inviati, ma non riletti: %w", err)
	}
	e.Problemi = Differenze(e.Stato, m)
	e.OK = len(e.Problemi) == 0 && len(e.Rifiutati) == 0
	return e, nil
}

// Differenze confronta il mirror letto con quello voluto. Nessuna riga vuol dire che combaciano.
func Differenze(s *Stato, m Mirror) []string {
	x := s.Sessione
	if x.Destinazione == "" && len(x.Sorgenti) == 0 {
		return []string{"sullo switch non c'è nessun mirror"}
	}
	var r []string
	if x.Destinazione != m.Destinazione {
		letta := x.Destinazione
		if letta == "" {
			letta = "nessuna"
		}
		r = append(r, fmt.Sprintf("destinazione letta %s, attesa %s", letta, m.Destinazione))
	}
	manca := func(a, b []string) (d []string) {
		for _, p := range ordinate(a) {
			if !slices.Contains(b, p) {
				d = append(d, p)
			}
		}
		return
	}
	if d := manca(m.Sorgenti, x.Sorgenti); d != nil {
		r = append(r, "sorgenti mancanti: "+strings.Join(d, ", "))
	}
	if d := manca(x.Sorgenti, m.Sorgenti); d != nil {
		r = append(r, "sorgenti in più: "+strings.Join(d, ", "))
	}
	if !x.Attiva {
		r = append(r, "il mirror è scritto ma non attivo")
	}
	if s.Dialetto == Enterprise && !x.Network {
		r = append(r, "la destinazione non è in modalità network: l'apparato collegato può restare isolato")
	}
	return r
}
