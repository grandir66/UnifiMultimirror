package motore

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

// Salvata è una configurazione messa da parte con un nome.
type Salvata struct {
	Nome   string `json:"nome"`
	Mirror Mirror `json:"mirror"`
	Quando string `json:"quando"`
}

// Voce è uno switch dell'elenco. La password non sta qui: va nel Portachiavi.
type Voce struct {
	Nome           string    `json:"nome"`
	Indirizzo      string    `json:"indirizzo"`
	Utente         string    `json:"utente"`
	Impronta       string    `json:"impronta,omitempty"`
	Mirror         *Mirror   `json:"mirror,omitempty"`    // l'ultimo applicato: è quello che «Riapplica» e il controllo automatico rimettono
	Applicato      string    `json:"applicato,omitempty"` // quando
	Configurazioni []Salvata `json:"configurazioni,omitempty"`
}

// Archivio è l'elenco degli switch, in un file dell'utente e mai nella cartella del programma.
type Archivio struct{ File string }

// NuovoArchivio usa la cartella delle impostazioni dell'utente.
func NuovoArchivio() (Archivio, error) {
	d, err := os.UserConfigDir()
	return Archivio{filepath.Join(d, "UnifiMultimirror", "switch.json")}, err
}

// Leggi dà l'elenco; un file che non c'è è un elenco vuoto, un file rotto è un errore.
func (a Archivio) Leggi() ([]Voce, error) {
	b, err := os.ReadFile(a.File)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var v []Voce
	if err := json.Unmarshal(b, &v); err != nil {
		return nil, fmt.Errorf("l'elenco degli switch non si legge (%s): %w", a.File, err)
	}
	return v, nil
}

// Scrivi salva l'elenco, sostituendo il file in un colpo solo.
func (a Archivio) Scrivi(v []Voce) error {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	if err = os.MkdirAll(filepath.Dir(a.File), 0o700); err != nil {
		return err
	}
	if err = os.WriteFile(a.File+".nuovo", b, 0o600); err != nil {
		return err
	}
	return os.Rename(a.File+".nuovo", a.File)
}

// ErrSenzaPortachiavi: su questo computer la password non si salva e si scrive ogni volta.
var ErrSenzaPortachiavi = errors.New("su questo computer la password non si può salvare")

const servizio = "UnifiMultimirror"

// SalvaPassword la mette nel Portachiavi del Mac. Passa dallo stdin di «security», mai fra gli argomenti,
// e in base64: «security» restituisce in esadecimale ciò che non è ASCII.
func SalvaPassword(indirizzo, utente, password string) error {
	if runtime.GOOS != "darwin" {
		return ErrSenzaPortachiavi
	}
	conto := utente + "@" + indirizzo
	if strings.ContainsAny(conto, "\"\\\r\n") {
		return errors.New("indirizzo o utente con caratteri non ammessi")
	}
	c := exec.Command("/usr/bin/security", "-i")
	c.Stdin = strings.NewReader(fmt.Sprintf("add-generic-password -U -s %s -a \"%s\" -w %s\n", servizio, conto,
		base64.StdEncoding.EncodeToString([]byte(password))))
	if err := c.Run(); err != nil {
		return fmt.Errorf("password non salvata nel Portachiavi: %w", err)
	}
	// «security -i» esce con 0 anche se il comando dentro fallisce: si controlla rileggendo.
	if p, err := Password(indirizzo, utente); err != nil || p != password {
		return errors.New("password non salvata nel Portachiavi")
	}
	return nil
}

// Password la rilegge; "" se non è mai stata salvata.
func Password(indirizzo, utente string) (string, error) {
	if runtime.GOOS != "darwin" {
		return "", nil
	}
	b, err := exec.Command("/usr/bin/security", "find-generic-password", "-s", servizio, "-a", utente+"@"+indirizzo, "-w").Output()
	var x *exec.ExitError
	if errors.As(err, &x) && x.ExitCode() == 44 { // voce inesistente
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("il Portachiavi non dà la password: %w", err)
	}
	p, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(b)))
	return string(p), err
}

// TogliPassword la cancella dal Portachiavi; se non c'è non fa niente.
func TogliPassword(indirizzo, utente string) {
	if runtime.GOOS == "darwin" {
		exec.Command("/usr/bin/security", "delete-generic-password", "-s", servizio, "-a", utente+"@"+indirizzo).Run()
	}
}
