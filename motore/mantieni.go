package motore

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"time"
)

// Controllo è l'esito di un controllo automatico.
type Controllo struct {
	Quando string `json:"quando"`
	Esito  string `json:"esito"` // «a posto», «rimesso» oppure «errore»
	Testo  string `json:"testo"`
}

// Ora scrive il momento attuale come lo salva il programma.
func Ora() string { return time.Now().Format(time.RFC3339) }

// Mantieni rilegge lo switch e rimette il mirror solo se manca o è diverso.
func Mantieni(a Accesso, m Mirror) Controllo {
	male := func(err error) Controllo { return Controllo{Ora(), "errore", err.Error()} }
	w, err := Apri(a)
	if err != nil {
		return male(err)
	}
	defer w.Chiudi()
	s, err := w.Leggi()
	if err != nil {
		return male(err)
	}
	d := Differenze(s, m)
	if len(d) == 0 {
		return Controllo{Ora(), "a posto", "il mirror c'è ed è quello giusto"}
	}
	e, err := w.Applica(s, m)
	if err != nil {
		return male(err)
	}
	if !e.OK {
		return male(errors.New("rimesso, ma non torna: " + strings.Join(append(e.Problemi, e.Rifiutati...), "; ")))
	}
	return Controllo{Ora(), "rimesso", "prima: " + strings.Join(d, "; ")}
}

var reNonNome = regexp.MustCompile(`[^A-Za-z0-9]+`)

// NomeFile rende un indirizzo usabile come nome di file.
func NomeFile(indirizzo string) string {
	return strings.Trim(reNonNome.ReplaceAllString(indirizzo, "-"), "-")
}

// Blocca impedisce che finestra e controllo automatico scrivano insieme sullo stesso switch: senza, il
// controllo potrebbe leggere un mirror cambiato a metà e rimettere quello vecchio. Aspetta al massimo max.
func (a Archivio) Blocca(indirizzo string, max time.Duration) (func(), error) {
	d := filepath.Dir(a.File)
	if err := os.MkdirAll(d, 0o700); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(filepath.Join(d, NomeFile(indirizzo)+".occupato"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	for fine := time.Now().Add(max); ; time.Sleep(200 * time.Millisecond) {
		if err = syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err == nil {
			return func() { f.Close() }, nil
		}
		if time.Now().After(fine) {
			f.Close()
			return nil, errors.New("un altro controllo sta lavorando su questo switch: riprova fra poco")
		}
	}
}

func (a Archivio) fileControlli(indirizzo string) string {
	return filepath.Join(filepath.Dir(a.File), "controlli-"+NomeFile(indirizzo)+".json")
}

// Controlli dà gli ultimi controlli automatici, dal più recente.
func (a Archivio) Controlli(indirizzo string) []Controllo {
	var c []Controllo
	b, err := os.ReadFile(a.fileControlli(indirizzo))
	if err == nil && json.Unmarshal(b, &c) != nil {
		return []Controllo{{Esito: "errore", Testo: "il registro dei controlli non si legge"}}
	}
	return c
}

// SegnaControllo aggiunge un controllo al registro, che tiene gli ultimi 50.
func (a Archivio) SegnaControllo(indirizzo string, c Controllo) error {
	v := append([]Controllo{c}, a.Controlli(indirizzo)...)
	b, err := json.MarshalIndent(v[:min(len(v), 50)], "", " ")
	if err != nil {
		return err
	}
	f := a.fileControlli(indirizzo)
	if err = os.WriteFile(f+".nuovo", b, 0o600); err != nil {
		return err
	}
	return os.Rename(f+".nuovo", f)
}

// TogliControlli cancella il registro dei controlli di uno switch.
func (a Archivio) TogliControlli(indirizzo string) { os.Remove(a.fileControlli(indirizzo)) }
