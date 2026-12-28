# Changelog

Formato [Keep a Changelog](https://keepachangelog.com/it/1.1.0/).

## [Non rilasciato]

### Corretto
- **Elenco dei moduli Go**: `golang.org/x/crypto` era segnato come indiretto e mancava `golang.org/x/sys`. Le versioni usate non cambiano.
- **Primo giro sul 48 PoE vero e sul Pro Max** (0.3.1, 28/12/2026). Velocità e collegamento erano vuoti, perché questo switch
  scrive «1000 Full» dove l'aggregator scrive «1G Full». I gruppi vuoti non riempiono più la tabella. Le colonne utili a
  scegliere stanno tutte in una finestra da 1600; in fondo restano collegamento e VLAN con etichetta. CDP è «non previsto»
  dove lo switch non ha il comando, «non letto» solo se qualcosa va storto. La password si salva anche se poi la lettura
  non riesce, così non va riscritta a ogni prova.
- **Pro Max: configurazione ferma alla prima pagina** (0.3.1). Ha una riga di comando diversa dalle altre due: l'app chiede di
  non dividere in pagine. Se si ferma ancora, l'errore dice su quale testo. Il rapporto legge la configurazione per ultima, così un blocco non nasconde le altre risposte.

### Aggiunto
- **Controllo del repository e dei moduli** (`go run ./strumenti/controlla`): segnala dati interni nei file e nella storia, copia separata
  da GitHub, moduli Go alterati, ritirati, vecchi o con vulnerabilità note. Un controllo che non riesce risulta «non controllato».
- **Pubblicazione open source**: licenza MIT in `LICENSE`, `CONTRIBUTING.md` e tabella dei modelli in `docs/modelli.md`.
- **USW-Pro-48-PoE tra i modelli provati** (0.5.1, 28/12/2026): il primo «Applica» non chiede più conferma, perché il traffico è stato
  visto arrivare sull'apparato collegato alla porta di destinazione.
- **Schema dello switch** (0.5.0, 28/12/2026). Sopra la tabella, le porte come sul frontale con
  numero, velocità e VLAN principale. Un clic sceglie chi si copia o chi riceve; per una porta in un gruppo sceglie il gruppo. I tasti
  delle VLAN filtrano schema e tabella. La porta che riceve ora è gialla anche in tabella, per avere un segno solo.
- **Pro Max** (0.4.0, 28/12/2026): terzo dialetto, dal primo rapporto vero. Ha comandi, nomi di porta e tabelle diversi dagli altri
  due, quindi prima non si riconosceva nessuna porta. Accanto al nome c'è il numero scritto sullo switch (33 è `tw1`). Le
  porte di un gruppo si copiano una per una. La scrittura è presa dai manuali della stessa famiglia e resta «mai provata»:
  il primo «Applica» chiede conferma e vale solo se la rilettura combacia, nelle due direzioni.
- **Chi è collegato a ogni porta** (0.3.0, 28/12/2026): colonne «Collegato a», «Sua porta», «Indirizzo»
  e «Visto con», per scegliere le porte da copiare senza indovinare. LLDP e CDP si leggono dallo switch. MNDP, l'annuncio
  di MikroTik, lo switch non lo legge: lo ascolta il computer e la porta si trova dalla tabella degli indirizzi dello
  switch, quindi l'apparato può non essere collegato direttamente. Un protocollo che lo switch non ha compare come «non
  letto», non come «nessun vicino». Il controllo automatico non legge i vicini. Le risposte entrano nel rapporto.
- **Rapporto di lettura** (0.2.0, 27/12/2026): un file in Documenti con le risposte dello switch ai soli comandi di lettura,
  per capire i modelli che l'app non riconosce; prima diceva solo «non si riconosce nessuna porta». Si può fare anche per
  uno switch che non si riesce ad aggiungere. Della configurazione passano solo le righe che servono: password, chiavi e
  tutto ciò che non si riconosce restano nascosti.
- **Conferma sui modelli mai provati** (0.2.0): uno switch sconosciuto viene letto come un aggregator, quindi il primo
  «Applica» su un modello non provato chiede conferma. Non la chiede più dopo che su quello switch è riuscito.
- **App con finestra 0.1.0** (27/12/2026, `app/`, `mac/`): sostituisce il Python. Configurazioni salvate con un nome ed
  elenco esportabile, perché il controller cancella il mirror e va rimesso uguale; «Mantieni in automatico» e comando
  `mantieni`, che rileggono lo switch e scrivono solo se il mirror manca o è diverso. Finestra e controllo automatico non
  scrivono mai insieme sullo stesso switch; l'app chiusa a metà di «Applica» prima finisce.
- **Motore in Go** (27/12/2026, `motore/`): primo pezzo dell'app con finestra che sostituirà il Python, per avere un
  programma solo senza `.venv`. Dice «riuscito» solo se la rilettura combacia, espande gli intervalli di porte, ricorda più
  switch, controlla che la chiave dello switch non sia cambiata e tiene la password nel Portachiavi. Provato con uno switch
  finto, non ancora su uno vero.
- **Dialetto Enterprise** (20/11/2026, `dialetti.py`): gli USW Enterprise hanno una CLI di tipo
  Cisco, porte `tw1-8`/`te1-2`, niente `monitor session 1 mode`, e la sessione non compare nella running-config.
  La TUI riconosce il dialetto dalla running-config, legge porte e sessione, manda i comandi giusti (destinazione
  `network`, così l'apparato collegato resta gestibile) e verifica con `show monitor session 1`. Anche gli script
  generati usano apertura e chiusura del dialetto. Il menu classico (`main.py`) resta solo EdgeSwitch.

### Tolto
- **Programma in Python** (27/12/2026): TUI, menu numerato, script generati e il vecchio `ssh_script.py`. L'app fa le stesse
  cose ed è provata su un USW-Pro-Aggregation vero. Con loro spariscono gli script che dicevano «applicata» senza controllare e
  quello che mandava i comandi dell'aggregator all'ultimo switch usato.

### Modificato
- Paginazione «More: <space>» dell'Enterprise gestita: prima la running-config si fermava alla prima pagina.
- La TUI ricrea il parser a ogni lettura: prima le sorgenti si accumulavano a ogni ricarica.
- **Applica verifica sullo switch** (19/11/2026): prima diceva «applicata» anche se lo
  switch rifiutava un comando. Ora legge gli errori della CLI e rilegge la configurazione;
  il successo arriva solo se destinazione, sorgenti e sessione attiva combaciano. La TUI
  ricarica comunque la tabella, così mostra lo stato vero.
- La TUI chiede anche l'utente SSH (19/11/2026): era fisso `admin`, ma gli switch di un altro sito
  possono avere un utente diverso (impostato nella console UniFi del sito).
- README: avvio con `.venv` (la TUI non partiva dal vecchio `ssh_env/`, privo di textual).
