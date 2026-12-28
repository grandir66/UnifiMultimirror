# UnifiMultimirror

Copia il traffico di **più porte** di uno switch Ubiquiti UniFi verso una porta sola (port mirroring), per esempio
quella di un sensore di rete. Il controller UniFi prevede una sola porta sorgente: l'app usa la CLI dello switch via SSH.

App con finestra per Mac, e un file solo per Linux (la pagina si apre nel browser). Non si installa niente.

- **Elenco degli switch**, con lo stato del mirror; password nel Portachiavi del Mac, su Linux si scrive ogni volta.
- **Tabella delle porte**: spunti quelle da copiare, scegli quella che riceve, vedi i comandi prima di mandarli.
- **Chi c'è dietro ogni porta**: nome, porta e indirizzo degli apparati che si annunciano con LLDP, CDP o MNDP (MikroTik).
  MNDP lo sente il computer, non lo switch: si vedono solo i MikroTik delle reti a cui il computer è collegato.
- **Applica** scrive, rilegge lo switch e dice «Mirror attivo» solo se combacia.
- **Configurazioni salvate** con un nome, per ogni switch; elenco intero esportabile e importabile (senza password).
- **Mantieni in automatico**: il controller cancella il mirror quando riscrive la configurazione dello switch. A
  intervalli l'app rilegge lo switch e rimette l'ultimo mirror applicato, solo se manca o è diverso.
- **Rapporto**: salva in Documenti le risposte dello switch ai soli comandi di lettura, con password e chiavi nascoste.
  Serve per i modelli che l'app non riconosce.

Sui modelli su cui non è ancora stata provata, il primo «Applica» chiede conferma.

## Costruirla

Servono Go e, per l'app Mac, gli strumenti da riga di comando di Xcode.

```bash
bash scripts/costruisci.sh
```

In `dist/` restano `UnifiMultimirror.app` col suo zip e i due file per Linux (`amd64`, `arm64`). L'app non è firmata con
un certificato Apple: copiata su un altro Mac, la prima volta va autorizzata in Impostazioni → Privacy e sicurezza.

## Dal terminale

```bash
unifimultimirror mantieni --switch <nome o indirizzo>      # con l'elenco di questo computer
unifimultimirror mantieni --indirizzo <ip> --utente admin --impronta SHA256:… \
  --destinazione 0/3 --sorgenti 0/4,0/8 --password-file /etc/unifimultimirror/<ip>.password
```

Esce con 0 se il mirror è a posto o è stato rimesso, con 1 se qualcosa non va, con 2 se il comando è scritto male.
«Mostra il comando…», nella finestra, prepara la riga di cron per una macchina Linux sempre accesa.

## Switch

| | EdgeSwitch (USW-Pro-Aggregation, USW-Pro-48-PoE) | USW Enterprise | USW Pro Max |
|---|---|---|---|
| Porte | `0/1`, gruppi `3/1` | `tw1`, `te1` | `gi1`, `tw1`, `te1` |
| Provata | su due veri, firmware 7.1.26 e 7.6.11 | con uno switch finto | lettura su uno vero (7.6.11), scrittura solo con uno finto |

Il dettaglio per modello è in [`docs/modelli.md`](docs/modelli.md). L'app riconosce il tipo da sola. Su un EdgeSwitch manda:

```
no monitor session 1
monitor session 1 destination interface 0/3
monitor session 1 source interface 0/4
monitor session 1 source interface 0/8
monitor session 1 mode
```

Sugli Enterprise la destinazione è in modalità `network`: la porta riceve la copia e continua a passare il traffico
normale, così l'apparato collegato resta raggiungibile.

Sui Pro Max la porta di destinazione riceve solo la copia, le porte di un gruppo si scelgono una per una e il comando è uno:

```
no mirror session 1
mirror session 1 destination interface te3
mirror session 1 source interfaces gi1-9,tw3 both
```

## Com'è fatta

- `motore/`: parla con lo switch, legge le porte, scrive e verifica; elenco degli switch e controllo automatico.
- `app/`: server locale su `127.0.0.1` con la pagina, e il comando `mantieni`.
- `mac/`: la finestra per Mac.
- `internal/finto`: lo switch finto delle prove. Si lanciano con `go test ./...`.
- `strumenti/controlla`: cerca le anomalie del repository e dei moduli Go, vedi sotto.

## Controllo del repository e dei moduli

```bash
go run ./strumenti/controlla
```

Legge soltanto e dice, voce per voce, «A POSTO», «AVVISO», «ANOMALIA» o «NON CONTROLLATO»:

- **Repository**: indirizzi, posta, chiavi e nomi di switch veri nei file e nella storia di git (i nomi li prende dall'elenco
  dell'app su questo computer, altre parole con `--parole file`); file ignorati ma pubblicati; storia separata da GitHub; changelog.
- **Moduli Go**: elenco non in ordine, contenuto diverso dall'originale, versioni ritirate o vecchie, vulnerabilità note.

I dati trovati escono coperti. Serve la rete; le vulnerabilità vengono da `vuln.go.dev`.

## Contribuire

Il contributo più utile è un rapporto di lettura da un modello non ancora provato: vedi [`CONTRIBUTING.md`](CONTRIBUTING.md).

## Licenza

[MIT](LICENSE). Progetto indipendente, non affiliato a Ubiquiti. UniFi ed EdgeSwitch sono marchi di Ubiquiti Inc.
