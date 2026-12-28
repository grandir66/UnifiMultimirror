# Modelli

«Provato» vuol dire che su uno switch vero la rilettura dopo «Applica» combacia e il traffico copiato è arrivato alla
porta di destinazione. Sugli altri il primo «Applica» chiede conferma.

| Modello | Firmware | Lettura | Mirror |
|---|---|---|---|
| USW-Pro-Aggregation | 7.1.26 | su uno vero | provato |
| USW-Pro-48-PoE | 7.6.11 | su uno vero | provato |
| USW-Pro-Max-48-PoE | 7.6.11 | su uno vero | solo con uno switch finto |
| USW-Enterprise-8-PoE | 7.6.11 | solo con uno switch finto | solo con uno switch finto |
| US-16-XG, US-8, USW-Flex, USW-Flex-XG | — | da provare | da provare |
| USW-Flex-2.5G-8 (anche PoE) | — | da provare: firmware di un'altra famiglia, può non avere questa CLI | da provare |

## Come si prova un modello

1. Collegamento: le porte e i gruppi mostrati sono quelli giusti.
2. «Applica» con una porta di destinazione **libera** e una sorgente sola.
3. La rilettura combacia e sulla destinazione arriva traffico fra altri apparati, non solo broadcast e multicast.
4. «Controlla adesso» risponde «A posto».
5. Si toglie il mirror di prova.
