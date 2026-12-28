# AGENTS.md — UnifiMultimirror

Mirroring multiplo delle porte UniFi, che il controller non prevede. App in Go con finestra: `motore/`, `app/`, `mac/`;
costruzione e uso nel `README.md`, architettura e trappole in `CONTEXT.md`.

## Regole del repo

- Il repo è **pubblico**: niente indirizzi, nomi di switch, clienti, sensori o credenziali di reti vere, neanche nei messaggi
  di commit. Nelle prove si usano `192.0.2.x`, MAC `02:00:00:…` e nomi inventati.
- Gli appunti di lavoro stanno in `TASKS.md`, che resta locale e fuori da git.
- Un modello entra in `provati` solo quando «Applica» è riuscito su uno vero e il traffico è arrivato alla destinazione.
- Dopo ogni modifica: `go test ./...` verde e `CHANGELOG.md` aggiornato.
- Prima di ogni push: `go run ./strumenti/controlla` senza anomalie.
