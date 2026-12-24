# Backup, restauração e atualização

Os comandos abaixo valem para uma instalação feita com o `install.sh`. Eles rodam como root na pasta
da instalação, `/opt/firezap-api`, salvo quando o passo diz outra coisa. Com o `docker-compose.yml`
de desenvolvimento, os mesmos comandos funcionam a partir da pasta do repositório. Se a API usa um
PostgreSQL seu, use `pg_dump` e `pg_restore` nesse banco do mesmo jeito.

## O que guardar

Tudo o que a API sabe fica em dois lugares:

| O quê | Onde | O que tem |
|---|---|---|
| O banco | Volume Docker `firezap-api_pgdata` | Instâncias, sessões do WhatsApp (o vínculo com cada celular), chaves, webhooks, eventos em espera, etiquetas, descadastros, registro de envios, configurações do modo Cloud API |
| `.env` | `/opt/firezap-api/.env` | Chave de administrador, senha do banco, `FZ_DATA_KEY`, todas as configurações |

Nada fica guardado em arquivos fora do banco. O resto se refaz:
- o instalador baixa de novo o `docker-compose.yml` e o `install.sh`, e escreve um `Caddyfile` novo;
- o Caddy pede os certificados HTTPS de novo sozinho.

**Um backup é tão sensível quanto o servidor.** O banco guarda as sessões do WhatsApp: quem tem uma
cópia consegue ler e enviar como esses números até cada celular remover o aparelho conectado. O
`.env` guarda a chave de administrador e a `FZ_DATA_KEY`, que decifra os tokens e segredos de app
do modo Cloud API gravados no banco. Deixe os backups legíveis só pelo root, cifre-os quando saírem
da máquina, e guarde a cópia do `.env` separada dos dumps do banco.

**Sem o `.env`, os segredos do modo Cloud API se perdem.** Uma restauração sem a `FZ_DATA_KEY`
certa traz todas as instâncias do modo Cloud API de volta fora do ar, até o token de acesso e a
chave secreta do app de cada uma serem enviados de novo (veja [Configuração](11-configuration.md)).

## Backup

### Uma cópia agora

```bash
cd /opt/firezap-api
install -d -m 700 /var/backups/firezap-api
docker compose exec -T postgres pg_dump -U firezap -d firezap -Fc \
  > /var/backups/firezap-api/firezap-api-$(date +%Y%m%d-%H%M).dump
cp -p .env /var/backups/firezap-api/env
```

O `pg_dump` copia uma foto consistente com a API funcionando, então nada precisa parar. Não copie a
pasta do volume com o banco rodando: essa cópia pode não abrir.

### Todo dia, sozinho

Salve isto como `/usr/local/bin/firezap-api-backup`:

```bash
#!/usr/bin/env bash
# Daily dump of the FireZAP API database and copy of its .env. Keeps 7 days.
set -euo pipefail
umask 077
D=/var/backups/firezap-api
mkdir -p "$D"
F="$D/firezap-api-$(date +%Y%m%d-%H%M).dump"
cd /opt/firezap-api
docker compose exec -T postgres pg_dump -U firezap -d firezap -Fc > "$F.part"
mv "$F.part" "$F"
cp -p .env "$D/env"
find "$D" -name 'firezap-api-*.dump*' -mtime +7 -delete
```

O dump é gravado como `.part` e só é renomeado no fim. Assim, um dump interrompido, por exemplo por
disco cheio ou reinício, nunca parece um dump bom.

Dê permissão de execução e agende (aqui, às 03:30 todo dia):

```bash
chmod 700 /usr/local/bin/firezap-api-backup
echo '30 3 * * * root /usr/local/bin/firezap-api-backup' > /etc/cron.d/firezap-api-backup
```

### Fora do servidor

Um backup no próprio disco do servidor se perde junto com o servidor. Cifre e copie para outro
lugar, por exemplo:

```bash
gpg --symmetric --cipher-algo AES256 /var/backups/firezap-api/firezap-api-20270105-0330.dump
scp /var/backups/firezap-api/firezap-api-20270105-0330.dump.gpg backup@outro-servidor:
```

Guarde a senha longe do servidor. A cópia do servidor inteiro feita pelo seu provedor (snapshot)
também serve, desde que você já tenha restaurado uma pelo menos uma vez.

### Conferir um backup

Isto lista o que o arquivo tem; um erro quer dizer que o arquivo está estragado:

```bash
docker compose exec -T postgres pg_restore --list < /var/backups/firezap-api/firezap-api-20270105-0330.dump | head
```

O único teste completo é restaurar. De vez em quando, restaure um backup em outra máquina, com os
passos abaixo.

## Restauração

### No mesmo servidor

Isto troca o banco inteiro pelo backup. Instâncias, sessões, chaves e webhooks voltam a ficar como
estavam quando o backup foi feito.

```bash
cd /opt/firezap-api
docker compose stop api
docker compose exec -T postgres dropdb -U firezap --force firezap
docker compose exec -T postgres createdb -U firezap firezap
docker compose exec -T postgres pg_restore -U firezap -d firezap --no-owner \
  < /var/backups/firezap-api/firezap-api-20270105-0330.dump
docker compose start api
```

Depois confira:
- `docker compose logs --since 2m api` mostra `instances restored`;
- cada número conectado registra `Successfully authenticated` em poucos segundos, sem QR Code novo;
- o painel lista as instâncias.

### Num servidor novo

1. **Pare a API do servidor antigo primeiro.** Se o servidor antigo ainda estiver no ar, rode
   `docker compose stop api` nele e faça um último backup. Enquanto dois servidores usam as mesmas
   sessões, um fica derrubando o outro: o log mostra `connection replaced by another session`.
2. **Ponha o `.env` antigo no lugar antes de instalar.** O instalador mantém as chaves de um `.env`
   que já existe, então o banco novo nasce com a mesma senha e a chave de administrador continua a
   mesma:
   ```bash
   install -d /opt/firezap-api
   install -m 600 env /opt/firezap-api/.env
   ```
3. **Instale a versão que fez o backup, ou uma mais nova.** Veja o `FZ_VERSION` no `.env` antigo e
   rode o instalador com essa versão. Sem `--version`, o instalador grava `latest`:
   ```bash
   sudo bash install.sh --domain api.exemplo.com.br --version 0.14.1
   ```
4. **Restaure o dump.** Copie o arquivo do dump para o servidor novo e rode os comandos da seção
   anterior.
5. **Aponte o endereço para o servidor novo**, se ele mudou de servidor. As integrações continuam
   com a mesma URL e as mesmas chaves, e os webhooks seguem funcionando sem mudança.

O que muda depois de uma restauração:

- **Restaure na mesma versão ou numa mais nova.** Uma versão mais nova atualiza o banco sozinha ao
  subir. Uma mais velha pode se recusar a subir; veja
  [Voltar para a versão anterior](#voltar-para-a-versao-anterior).
- **Alguns números podem precisar ser conectados de novo.** Um número cujo celular removeu o
  aparelho conectado depois do backup volta como `logged_out` e precisa de um QR Code ou código de
  pareamento novo. Um número conectado depois do backup não está nele.
- **Alguns eventos de webhook podem chegar duas vezes.** Os eventos que estavam em espera quando o
  backup foi feito são entregues de novo. Os receptores já descartam repetidos pelo `id` (veja
  [Webhooks e eventos](04-webhooks-and-events.md)).

## Atualização

Antes de atualizar:

1. **Leia as [Novidades](10-changelog.md).** Enquanto a versão for 0.x, uma versão menor (0.14 →
   0.15) pode mudar a API. Uma versão de correção (0.14.0 → 0.14.1) só corrige.
2. **Faça um backup** (acima).

Depois rode:

```bash
sudo bash /opt/firezap-api/install.sh --update --version 0.14.1
```

O instalador baixa o `docker-compose.yml` atual, puxa as imagens, reinicia a API e mostra a versão
que ficou rodando. A API atualiza o banco sozinha ao subir. Os números conectados voltam sozinhos
em segundos, sem QR Code novo. A API só fica fora durante o reinício, alguns segundos; as chamadas
feitas nesse intervalo falham e devem ser repetidas. Os eventos de webhook esperam no banco e são
entregues depois do reinício.

Sem `--version`, o `--update` mantém a versão escrita em `FZ_VERSION` no `.env`:
- `latest` vai para a release mais nova;
- um número fixo continua onde está, e o instalador avisa.

Em produção, prefira um número fixo. Assim, um reinício do servidor ou um `docker compose pull`
nunca troca a versão de surpresa.

O mesmo à mão:

```bash
cd /opt/firezap-api
sed -i 's/^FZ_VERSION=.*/FZ_VERSION=0.14.1/' .env
docker compose pull api && docker compose up -d api
```

Para conferir o resultado:
- `curl -s http://127.0.0.1:8080/` mostra a versão rodando (use o `FZ_LOCAL_PORT` se você trocou a
  porta);
- `docker compose logs --since 2m api` mostra a subida;
- o painel mostra as instâncias conectadas de novo.

## Voltar para a versão anterior

```bash
cd /opt/firezap-api
sed -i 's/^FZ_VERSION=.*/FZ_VERSION=0.14.0/' .env
docker compose pull api && docker compose up -d api
```

As mudanças que a própria API faz no banco só acrescentam tabelas e colunas. Por isso a versão
anterior costuma subir no banco já atualizado e ignora o que não conhece.

A exceção é o armazenamento das sessões do WhatsApp. Se uma atualização o mudou, a versão mais
velha se recusa a subir com `prepare session store: unsupported database schema version`. Nesse
caso, restaure o backup feito antes da atualização; o que foi feito depois dele se perde. As
Novidades avisam quando uma versão muda o armazenamento das sessões.

Toda versão publicada pode ser puxada de novo pelo número (existem imagens a partir da 0.4.0).
Então o `--update` apagar imagens antigas do disco não impede a volta.

## PostgreSQL

A imagem do banco é fixa no PostgreSQL 17, e o `--update` só traz as atualizações menores dele. A
passagem para a próxima versão principal do PostgreSQL precisa de um dump e uma restauração como os
de cima. Ela virá com passos próprios nas Novidades.
