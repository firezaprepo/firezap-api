# Localização, enquetes, status e perfil

## Localização

`POST /instances/{id}/messages/location` envia um ponto no mapa. Funciona nos dois modos:

```bash
curl -X POST https://api.example.com/instances/loja/messages/location \
  -H "Authorization: Bearer $KEY" -H "Content-Type: application/json" \
  -d '{"to": "5511900000002", "latitude": -23.5613, "longitude": -46.6565, "name": "Loja Exemplo", "address": "Av. Paulista, 1000 - São Paulo"}'
```

`name` e `address` são opcionais. `url` (um link mostrado embaixo do local) só existe no modo Web.
`replyTo` faz dela uma resposta, como num texto. Como toda mensagem nova, passa pelos limites de
envio e é recusada (`409`) para quem está na lista de descadastro.

## Enquetes

`POST /instances/{id}/messages/poll` envia uma enquete para uma pessoa ou um grupo (só no modo
Web: a Cloud API não tem enquete).

```bash
curl -X POST https://api.example.com/instances/loja/messages/poll \
  -H "Authorization: Bearer $KEY" -H "Content-Type: application/json" \
  -d '{"to": "120363000000000001@g.us", "name": "Qual dia fica melhor para a reunião?", "options": ["Segunda", "Quarta", "Sexta"], "multiple": false}'
```

Uma enquete tem de 2 a 12 opções, todas diferentes e numa linha só: os votos são criptografados e
trazem só uma impressão digital (SHA-256) de cada opção escolhida, então é o texto da opção que as
diferencia. `multiple: true` deixa cada pessoa escolher várias opções.

Cada voto chega como o evento `poll.vote`:

```json
{ "pollId": "3EB0A1B2C3D4E5F60718", "name": "Qual dia fica melhor para a reunião?", "chat": "120363000000000001@g.us", "voter": "100000000000002@lid", "voterPn": "5511900000002@s.whatsapp.net", "fromMe": false, "selected": ["Quarta"], "timestamp": "2026-12-23T15:10:00Z" }
```

- Um voto novo da mesma pessoa **substitui** o anterior; `selected: []` quer dizer que ela retirou
  o voto. Guarde o último voto de cada `voter` para contar o resultado.
- A API lembra cada enquete que envia ou recebe por 30 dias, para transformar as impressões
  digitais de volta em nomes de opção. Numa enquete que ela não conhece (mais antiga, ou recebida
  antes da atualização), o evento traz `selectedHashes` (o SHA-256 de cada opção, em hexadecimal)
  no lugar dos nomes.
- Votos em enquetes criadas no celular, e em enquetes que outras pessoas mandam num grupo, também
  chegam.

## Status

`POST /instances/{id}/status` publica um status (os "stories" de 24 horas do WhatsApp), no modo Web:

```bash
# texto num fundo colorido
curl -X POST https://api.example.com/instances/loja/status \
  -H "Authorization: Bearer $KEY" -H "Content-Type: application/json" \
  -d '{"type": "text", "text": "Aberto hoje até as 22h!", "backgroundColor": "#1E3A5F", "font": 0}'

# imagem ou vídeo, com legenda
curl -X POST https://api.example.com/instances/loja/status \
  -H "Authorization: Bearer $KEY" -H "Content-Type: application/json" \
  -d '{"type": "image", "url": "https://files.example.com/promo.jpg", "caption": "Coleção nova"}'
```

| Campo | Observações |
|---|---|
| `type` | `text` (padrão), `image` ou `video`. |
| `text` | Status de texto: até 700 caracteres. |
| `backgroundColor` | Status de texto: `#RRGGBB` (padrão `#1E3A5F`). |
| `font` | Status de texto: `0` padrão, `1` simples, `2` manuscrita, `6` negrito, `7` cursiva, `8` arredondada, `9` extra negrito, `10` máquina de escrever. |
| `url` / `base64`, `mimetype`, `caption` | Imagem (JPEG ou PNG) ou vídeo (MP4 ou 3GP), como no `POST /messages/media`. |

A resposta traz o `id` do status; `DELETE /instances/{id}/status/{id}` o apaga antes das 24 horas.
Um status conta como uma mensagem nos limites de envio.

Quem vê segue a privacidade de status configurada no celular (meus contatos, meus contatos
exceto…, compartilhar somente com…). A API criptografa o status para os contatos que o aparelho
conectado conhece: um contato salvo no celular há pouquíssimo tempo pode demorar a ser incluído.

Publicar status exige a chave da instância ou a de admin: uma chave limitada não pode, porque o
status chega a todos os contatos.

## Perfil

`GET /instances/{id}/profile` lê o perfil do próprio número da instância:

```json
{ "phone": "5511900000001", "name": "Loja Exemplo", "about": "Aberto das 9h às 18h", "photo": "https://pps.whatsapp.net/v/…", "business": { "address": "Av. Paulista, 1000", "email": "contato@example.com", "categories": ["Shopping & retail"] } }
```

`PUT /instances/{id}/profile` muda só os campos enviados e responde o perfil como ficou:

| Campo | Modo Web | Modo Cloud API |
|---|---|---|
| `name` | Sim, até 25 caracteres | Não (`409`): muda no WhatsApp Manager, onde a Meta revisa |
| `about` (recado) | Sim, até 139 caracteres (o WhatsApp recusa vazio; um espaço deixa em branco) | Sim |
| `description`, `address`, `email`, `websites` (até 2), `vertical` | Não (`409`): muda no aplicativo WhatsApp Business | Sim |

`PUT /instances/{id}/profile/photo` (`url` ou `base64`, um JPEG ou PNG cortado em quadrado pelo
centro) e `DELETE /instances/{id}/profile/photo` trocam a foto no modo Web; no modo Cloud API a
foto muda no WhatsApp Manager.

Ler o perfil funciona com uma chave limitada de acesso `read`; mudar exige a chave da instância
ou a de admin. No painel, abra uma instância conectada: **Editar perfil** e **Publicar status**
ficam na seção **Número**.
