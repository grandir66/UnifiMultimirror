package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"
)

// versione fissa: un programma scaricato e lanciato non deve cambiare da solo
const govulncheck = "golang.org/x/vuln/cmd/govulncheck@v1.11.0"

// ordine controlla che go.mod e go.sum elenchino proprio i moduli usati.
func ordine(dir string) Esito {
	s, err := comando(dir, "go", "mod", "tidy", "-diff")
	if s != "" { // con differenze esce anche con errore
		return Esito{Anomalie: []string{"go.mod o go.sum non corrispondono ai moduli usati: si sistemano con «go mod tidy»"}}
	}
	return Esito{Errore: err}
}

// integri confronta i moduli scaricati su questo computer con le somme di go.sum.
func integri(dir string) Esito {
	if _, err := comando(dir, "go", "mod", "download"); err != nil {
		if strings.Contains(err.Error(), "checksum mismatch") || strings.Contains(err.Error(), "SECURITY ERROR") {
			return Esito{Anomalie: []string{err.Error()}}
		}
		return Esito{Errore: err}
	}
	if _, err := comando(dir, "go", "mod", "verify"); err != nil {
		return Esito{Anomalie: []string{err.Error()}}
	}
	return Esito{}
}

type modulo struct {
	Path, Version, Deprecated string
	Main                      bool
	Retracted                 []string
	Update                    *struct{ Version string }
	Replace                   *struct{ Path string }
}

// aggiornati guarda solo i moduli che finiscono nell'app, non quelli nominati di passaggio dai moduli stessi.
func aggiornati(dir string) Esito {
	s, err := comando(dir, "go", "list", "-deps", "-f", "{{with .Module}}{{if not .Main}}{{.Path}}{{end}}{{end}}", "./...")
	if err != nil {
		return Esito{Errore: err}
	}
	usati := strings.Fields(s)
	slices.Sort(usati)
	usati = slices.Compact(usati)
	if len(usati) == 0 {
		return Esito{}
	}
	s, err = comando(dir, "go", append([]string{"list", "-m", "-u", "-retracted", "-json"}, usati...)...)
	if err != nil {
		return Esito{Errore: err}
	}
	return leggiModuli(strings.NewReader(s))
}

func leggiModuli(r io.Reader) (e Esito) {
	for d := json.NewDecoder(r); ; {
		var m modulo
		if err := d.Decode(&m); errors.Is(err, io.EOF) {
			return e
		} else if err != nil {
			e.Errore = err
			return e
		}
		nome := m.Path + " " + m.Version
		if len(m.Retracted) > 0 {
			e.Anomalie = append(e.Anomalie, nome+" è stato ritirato da chi lo pubblica: "+strings.Join(m.Retracted, "; "))
		}
		if m.Deprecated != "" {
			e.Anomalie = append(e.Anomalie, nome+" è abbandonato: "+m.Deprecated)
		}
		if m.Replace != nil {
			e.Anomalie = append(e.Anomalie, nome+" è sostituito con "+m.Replace.Path)
		}
		if m.Update != nil {
			e.Avvisi = append(e.Avvisi, nome+": c'è la "+m.Update.Version)
		}
	}
}

func vulnerabilita(dir string) Esito {
	s, err := comando(dir, "go", "run", govulncheck, "-format", "json", "./...")
	if err != nil {
		return Esito{Errore: err}
	}
	return leggiVulnerabilita(strings.NewReader(s))
}

// leggiVulnerabilita: è un'anomalia se l'app arriva davvero alla funzione difettosa, un avviso se il modulo c'è ma quella funzione non si usa.
func leggiVulnerabilita(r io.Reader) (e Esito) {
	type passo struct{ Module, Version, Function string }
	type caso struct {
		passo
		corretta string
	}
	titoli, casi := map[string]string{}, map[string]caso{}
	finito := false
	for d := json.NewDecoder(r); ; {
		var m struct {
			Config  *struct{}
			OSV     *struct{ ID, Summary string }
			Finding *struct {
				OSV          string
				FixedVersion string `json:"fixed_version"`
				Trace        []passo
			}
		}
		if err := d.Decode(&m); errors.Is(err, io.EOF) {
			break
		} else if err != nil {
			e.Errore = err
			return e
		}
		finito = finito || m.Config != nil
		if m.OSV != nil {
			titoli[m.OSV.ID] = m.OSV.Summary
		}
		if f := m.Finding; f != nil && len(f.Trace) > 0 {
			if c, visto := casi[f.OSV]; !visto || c.Function == "" {
				casi[f.OSV] = caso{f.Trace[0], f.FixedVersion}
			}
		}
	}
	if !finito {
		e.Errore = errors.New("govulncheck non ha risposto")
	}
	for _, id := range slices.Sorted(maps.Keys(casi)) {
		c := casi[id]
		nome := c.Module
		if nome == "stdlib" {
			nome = "Go"
		}
		rimedio := "non c'è ancora una versione corretta"
		if c.corretta != "" {
			rimedio = "corretta dalla " + c.corretta
		}
		t := fmt.Sprintf("%s in %s %s: %s (%s)", id, nome, c.Version, titoli[id], rimedio)
		if c.Function != "" {
			e.Anomalie = append(e.Anomalie, t)
		} else {
			e.Avvisi = append(e.Avvisi, t+", l'app non usa la parte difettosa")
		}
	}
	return e
}
