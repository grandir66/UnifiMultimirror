// Controlla cerca le anomalie del repository e dei moduli Go da cui dipende l'app. Legge soltanto: non corregge niente.
//
//	go run ./strumenti/controlla [--parole file] [cartella]
//
// Esce con 0 se è tutto a posto, con 1 se c'è un'anomalia, con 2 se un controllo non si è potuto fare.
// «go run» riduce ogni errore a 1: per distinguere 1 da 2 va prima costruito con «go build».
package main

import (
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"

	"github.com/grandir66/UnifiMultimirror/motore"
)

// Esito è la risposta di un controllo. Errore vuol dire «non controllato», che è diverso da «a posto».
type Esito struct {
	Anomalie []string
	Avvisi   []string // da sapere, ma non fanno fallire
	Errore   error
}

type controllo struct {
	nome string
	fai  func(dir string) Esito
}

// comando lancia un programma nella cartella e ne dà l'uscita; l'errore porta con sé quello che ha scritto.
func comando(dir, nome string, arg ...string) (string, error) {
	c := exec.Command(nome, arg...)
	c.Dir = dir
	var sbagli strings.Builder
	c.Stderr = &sbagli
	b, err := c.Output()
	if err != nil {
		err = fmt.Errorf("%s %s: %w: %s", nome, arg[0], err, ultimaRiga(sbagli.String()))
	}
	return string(b), err
}

// ultimaRiga salta «exit status», che «go run» aggiunge in fondo e non dice niente.
func ultimaRiga(s string) string {
	ultima := ""
	for r := range strings.Lines(s) {
		if r = strings.TrimSpace(r); r != "" && !strings.HasPrefix(r, "exit status") {
			ultima = r
		}
	}
	return ultima
}

// parolePrivate sono nomi e indirizzi degli switch veri, dall'elenco dell'app su questo computer, più quelle del file, una per riga.
func parolePrivate(file string) ([]string, error) {
	a, err := motore.NuovoArchivio()
	if err != nil {
		return nil, err
	}
	voci, err := a.Leggi()
	if err != nil {
		return nil, err
	}
	var p []string
	for _, v := range voci {
		p = append(p, v.Nome, strings.Split(v.Indirizzo, ":")[0])
	}
	if file != "" {
		b, err := os.ReadFile(file)
		if err != nil {
			return nil, err
		}
		p = append(p, strings.Split(string(b), "\n")...)
	}
	return p, nil
}

func main() {
	file := flag.String("parole", "", "file con altre parole da non pubblicare, una per riga")
	flag.Parse()
	dir := "."
	if flag.NArg() > 0 {
		dir = flag.Arg(0)
	}
	parole, err := parolePrivate(*file)
	if err == nil {
		dir, err = filepath.Abs(dir)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	c := cercatore(parole)
	controlli := []controllo{
		{"Dati interni nei file", c.file},
		{"Dati interni nella storia di git", c.storia},
		{"File che git dovrebbe ignorare", ignorati},
		{"Copia locale e GitHub", allineato},
		{"Versione e changelog", versione},
		{"Elenco dei moduli (go.mod, go.sum)", ordine},
		{"Moduli scaricati uguali agli originali", integri},
		{"Moduli ritirati, sostituiti o vecchi", aggiornati},
		{"Vulnerabilità note", vulnerabilita},
	}
	esiti := make([]Esito, len(controlli))
	var attesa sync.WaitGroup
	for i, c := range controlli {
		attesa.Go(func() { esiti[i] = c.fai(dir) })
	}
	attesa.Wait()
	os.Exit(stampa(os.Stdout, controlli, esiti))
}
