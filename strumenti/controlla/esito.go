package main

import (
	"fmt"
	"io"
)

// stampa scrive una riga per controllo, coi dettagli sotto, e dà il codice d'uscita.
func stampa(w io.Writer, controlli []controllo, esiti []Esito) int {
	anomalie, avvisi, mancati := 0, 0, 0
	for i, e := range esiti {
		parola := "A POSTO"
		switch {
		case len(e.Anomalie) > 0:
			parola = "ANOMALIA"
		case e.Errore != nil:
			parola = "NON CONTROLLATO"
		case len(e.Avvisi) > 0:
			parola = "AVVISO"
		}
		fmt.Fprintf(w, "%-16s %s\n", parola, controlli[i].nome)
		for _, r := range append(append([]string{}, e.Anomalie...), e.Avvisi...) {
			fmt.Fprintf(w, "%17s- %s\n", "", r)
		}
		if e.Errore != nil {
			mancati++
			fmt.Fprintf(w, "%17s- controllo non finito: %v\n", "", e.Errore)
		}
		anomalie += len(e.Anomalie)
		avvisi += len(e.Avvisi)
	}
	fmt.Fprintf(w, "\nAnomalie: %d. Avvisi: %d. Controlli non finiti: %d.\n", anomalie, avvisi, mancati)
	switch {
	case anomalie > 0:
		return 1
	case mancati > 0:
		return 2
	}
	return 0
}
