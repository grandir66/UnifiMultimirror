package main

import (
	"bytes"
	"encoding/xml"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/grandir66/UnifiMultimirror/motore"
)

// mantieni è il comando che gira da solo: controlla uno switch e rimette il mirror se manca.
// Esce con 0 se il mirror è a posto o è stato rimesso, con 1 se qualcosa non va, con 2 se il comando è scritto male.
func mantieni(arch motore.Archivio, args []string) int {
	f := flag.NewFlagSet("mantieni", flag.ContinueOnError)
	quale := f.String("switch", "", "nome o indirizzo di uno switch dell'elenco")
	ind := f.String("indirizzo", "", "indirizzo, per usarlo senza elenco")
	utente := f.String("utente", "admin", "utente SSH")
	impronta := f.String("impronta", "", "chiave dello switch, SHA256:…")
	dest := f.String("destinazione", "", "porta che riceve la copia")
	src := f.String("sorgenti", "", "porte da copiare, separate da virgole")
	filePw := f.String("password-file", "", "file che contiene solo la password")
	if f.Parse(args) != nil {
		return 2
	}
	sbagliato := func(t string) int {
		fmt.Fprintln(os.Stderr, "errore:", t)
		return 2
	}
	diElenco := *quale != ""
	if diElenco == (*ind != "") {
		return sbagliato("serve --switch oppure --indirizzo")
	}
	if diElenco {
		v, err := trovaVoce(arch, *quale)
		if err != nil {
			return sbagliato(err.Error())
		}
		*ind = v.Indirizzo
	}
	libera, err := arch.Blocca(*ind, time.Minute)
	if err != nil {
		fmt.Fprintln(os.Stderr, "errore:", err)
		return 1
	}
	defer libera()
	a := motore.Accesso{Indirizzo: *ind, Utente: *utente, Impronta: *impronta}
	m := motore.Mirror{Destinazione: *dest, Sorgenti: strings.Split(*src, ",")}
	var problema error
	if diElenco {
		// si rilegge adesso, col blocco preso: la finestra può aver appena cambiato il mirror
		v, err := trovaVoce(arch, *ind)
		if err != nil {
			return sbagliato(err.Error())
		}
		a.Utente, a.Impronta = v.Utente, v.Impronta
		if v.Mirror == nil {
			problema = errors.New("nessun mirror applicato da rimettere")
		} else {
			m = *v.Mirror
		}
	} else if *dest == "" || *src == "" || *filePw == "" {
		return sbagliato("con --indirizzo servono --destinazione, --sorgenti e --password-file")
	}
	if *filePw != "" {
		b, err := os.ReadFile(*filePw)
		if err != nil {
			problema = err
		}
		a.Password = strings.TrimRight(string(b), "\r\n")
	} else if a.Password, err = motore.Password(a.Indirizzo, a.Utente); err != nil {
		problema = err
	} else if a.Password == "" {
		problema = errors.New("la password di questo switch non è salvata")
	}
	c := motore.Controllo{Quando: motore.Ora(), Esito: "errore"}
	if problema != nil {
		c.Testo = problema.Error()
	} else {
		c = motore.Mantieni(a, m)
	}
	fmt.Printf("%s %s: %s\n", *ind, c.Esito, c.Testo)
	if err := arch.SegnaControllo(*ind, c); err != nil {
		fmt.Fprintln(os.Stderr, "registro dei controlli non scritto:", err)
	}
	if c.Esito == "errore" {
		return 1
	}
	return 0
}

func trovaVoce(arch motore.Archivio, x string) (motore.Voce, error) {
	voci, err := arch.Leggi()
	if err != nil {
		return motore.Voce{}, err
	}
	for _, v := range voci {
		if v.Indirizzo == x || strings.EqualFold(v.Nome, x) {
			return v, nil
		}
	}
	return motore.Voce{}, fmt.Errorf("lo switch %q non è nell'elenco", x)
}

// --- comandi da copiare ---

var reSemplice = regexp.MustCompile(`^[A-Za-z0-9_@%+=:,./-]+$`)

func virgolette(s string) string {
	if reSemplice.MatchString(s) {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

func riga(p ...string) string {
	for i := range p {
		p[i] = virgolette(p[i])
	}
	return strings.Join(p, " ")
}

type comandi struct {
	Qui   string `json:"qui"`   // su questo computer, con l'elenco e la password salvata
	Linux string `json:"linux"` // su una macchina Linux, tutto dentro la riga
	Cron  string `json:"cron"`
	Pw    string `json:"pw"` // il file della password sulla macchina Linux
}

const dirLinux = "/etc/unifimultimirror/"

func comandiPer(v motore.Voce, minuti int) (*comandi, error) {
	if v.Mirror == nil {
		return nil, errors.New("prima applica un mirror a questo switch: il comando rimette quello")
	}
	exe, err := eseguibile()
	if err != nil {
		return nil, err
	}
	c := &comandi{Qui: riga(exe, "mantieni", "--switch", v.Indirizzo), Pw: dirLinux + motore.NomeFile(v.Indirizzo) + ".password"}
	c.Linux = riga("/usr/local/bin/unifimultimirror", "mantieni", "--indirizzo", v.Indirizzo, "--utente", v.Utente, "--impronta", v.Impronta,
		"--destinazione", v.Mirror.Destinazione, "--sorgenti", strings.Join(v.Mirror.Sorgenti, ","), "--password-file", c.Pw)
	ogni := "*/" + strconv.Itoa(minuti)
	if minuti == 60 {
		ogni = "0"
	}
	// in cron «%» va protetto
	c.Cron = ogni + " * * * * root " + strings.ReplaceAll(c.Linux, "%", `\%`) + " 2>&1 | logger -t unifimultimirror"
	return c, nil
}

func eseguibile() (string, error) {
	x, err := os.Executable()
	if err != nil {
		return "", err
	}
	if strings.Contains(x, "/AppTranslocation/") {
		return "", errors.New("sposta prima l'app nella cartella Applicazioni e riaprila da lì")
	}
	return x, nil
}

// --- programmazione sul Mac (launchd) ---

type automatico struct {
	Possibile bool               `json:"possibile"` // solo sul Mac
	Minuti    int                `json:"minuti"`    // 0 = spento
	Spostata  bool               `json:"spostata"`  // il programma non è più dove lo cerca la programmazione
	Controlli []motore.Controllo `json:"controlli"`
}

func etichetta(ind string) string {
	return "io.github.grandir66.unifimultimirror." + motore.NomeFile(ind)
}

func filePlist(ind string) string {
	casa, _ := os.UserHomeDir()
	return filepath.Join(casa, "Library", "LaunchAgents", etichetta(ind)+".plist")
}

func launchctl(args ...string) error {
	b, err := exec.Command("/bin/launchctl", args...).CombinedOutput()
	if err != nil {
		return fmt.Errorf("launchctl %s: %s", args[0], strings.TrimSpace(string(b)))
	}
	return nil
}

func dominio() string { return "gui/" + strconv.Itoa(os.Getuid()) }

func plist(ind, exe, registro string, minuti int) []byte {
	x := func(s string) string {
		var b bytes.Buffer
		xml.EscapeText(&b, []byte(s))
		return b.String()
	}
	return fmt.Appendf(nil, `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict>
<key>Label</key><string>%s</string>
<key>ProgramArguments</key><array><string>%s</string><string>mantieni</string><string>--switch</string><string>%s</string></array>
<key>StartInterval</key><integer>%d</integer>
<key>StandardErrorPath</key><string>%s</string>
</dict></plist>
`, x(etichetta(ind)), x(exe), x(ind), minuti*60, x(registro))
}

func programma(arch motore.Archivio, ind string, minuti int) error {
	if runtime.GOOS != "darwin" {
		return errors.New("qui la programmazione si fa con la riga di cron")
	}
	f := filePlist(ind)
	launchctl("bootout", dominio()+"/"+etichetta(ind)) // se non c'era dà errore, e va bene
	if minuti == 0 {
		if err := os.Remove(f); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		return nil
	}
	exe, err := eseguibile()
	if err != nil {
		return err
	}
	if err = os.MkdirAll(filepath.Dir(f), 0o755); err != nil {
		return err
	}
	if err = os.WriteFile(f, plist(ind, exe, filepath.Join(filepath.Dir(arch.File), "automatico.log"), minuti), 0o644); err != nil {
		return err
	}
	// dopo «bootout» launchd può metterci un attimo a liberare il nome
	for i := 0; ; i++ {
		if err = launchctl("bootstrap", dominio(), f); err == nil {
			return nil
		}
		if i == 10 {
			os.Remove(f)
			return err
		}
		time.Sleep(300 * time.Millisecond)
	}
}

var (
	reMinuti = regexp.MustCompile(`<key>StartInterval</key><integer>(\d+)</integer>`)
	reExe    = regexp.MustCompile(`<array><string>([^<]*)</string>`)
)

func statoAutomatico(arch motore.Archivio, ind string) automatico {
	a := automatico{Possibile: runtime.GOOS == "darwin", Controlli: arch.Controlli(ind)}
	b, err := os.ReadFile(filePlist(ind))
	if !a.Possibile || err != nil {
		return a
	}
	if m := reMinuti.FindSubmatch(b); m != nil {
		n, _ := strconv.Atoi(string(m[1]))
		a.Minuti = n / 60
	}
	exe, _ := os.Executable()
	var x bytes.Buffer
	xml.EscapeText(&x, []byte(exe))
	if m := reExe.FindSubmatch(b); m != nil {
		a.Spostata = string(m[1]) != x.String()
	}
	return a
}

// provaAutomatico fa partire adesso il controllo programmato, dalla stessa strada che farà da solo.
func provaAutomatico(arch motore.Archivio, ind string) (*motore.Controllo, error) {
	prima := arch.Controlli(ind)
	if err := launchctl("kickstart", dominio()+"/"+etichetta(ind)); err != nil {
		return nil, err
	}
	for fine := time.Now().Add(2 * time.Minute); time.Now().Before(fine); time.Sleep(500 * time.Millisecond) {
		c := arch.Controlli(ind)
		if len(c) > 0 && (len(prima) == 0 || c[0] != prima[0]) {
			return &c[0], nil
		}
	}
	return nil, errors.New("il controllo è partito ma non ha lasciato un esito entro due minuti")
}
