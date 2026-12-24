# Versões e compatibilidade

A FireZAP API segue o [Versionamento Semântico](https://semver.org/lang/pt-BR/): uma versão é
`MAIOR.MENOR.CORREÇÃO`. Esta página diz com o que uma integração pode contar quando o servidor é
atualizado, e para o que ela deve estar pronta.

## Antes da 1.0

Enquanto a versão for `0.x`, uma versão menor (`0.16` → `0.17`) ainda pode mudar uma rota ou um
campo. Leia as [novidades](10-changelog.md) antes de atualizar e fixe a versão que você testou
(`install.sh --version X.Y.Z`, ou `FZ_VERSION` no `.env`). Versões de correção (`0.16.0` →
`0.16.1`) só corrigem.

## A partir da 1.0

Dentro da `1.x`, uma integração que funciona continua funcionando. Atualizar da `1.2` para a `1.7`
não pede mudança no seu código.

### O que é o contrato

Isto não muda dentro de uma versão maior:

- **Rotas:** todo caminho e método da [referência da API](#/reference), e a chave que cada um
  aceita.
- **Pedidos:** os campos que cada rota aceita, seus tipos e seu sentido. Um campo opcional continua
  opcional.
- **Respostas:** os campos que cada rota devolve, seus tipos e seu sentido, e o status HTTP de cada
  resultado.
- **Erros:** o `code` de cada erro e o status dele (veja [Erros](08-errors.md)).
- **Eventos:** os nomes dos eventos, o envelope (`id`, `event`, `instance`, `timestamp`, `data`) e
  os campos de cada `data`, nos webhooks e no monitor de eventos; os cabeçalhos do webhook e o
  cálculo da assinatura (veja [Webhooks e eventos](04-webhooks-and-events.md)).
- **MCP:** os nomes das ferramentas e seus argumentos (veja [MCP](07-mcp.md)).
- **Configuração:** as variáveis de ambiente e o que elas fazem (veja
  [Configuração](11-configuration.md)).

### O que pode mudar em qualquer versão

Sua integração deve estar pronta para isto, que não quebra nada:

- **Rotas novas**, e campos novos **opcionais** nos pedidos.
- **Campos novos nas respostas e nos eventos.** Ignore os campos que você não conhece; não falhe
  por causa deles.
- **Eventos novos.** Um webhook pode receber um `event` que você não conhece: responda `2xx` e
  ignore.
- **Códigos de erro novos.** Se aparecer um `code` que você não conhece, decida pelo status HTTP.
- **Mensagens.** O texto de `error`, das linhas de log e do painel pode mudar de redação. Compare
  códigos, nunca mensagens.
- **Ordem.** A ordem dos campos num objeto JSON, e dos itens de uma lista que a referência não diz
  que é ordenada.
- **Valores padrão.** Um valor padrão (de um limite, por exemplo) só muda numa versão menor, com
  aviso nas novidades. Defina a variável se você depende do valor dela.

Os pedidos são estritos: um campo desconhecido responde `400`. Por isso, só mande um campo novo
depois que o servidor estiver na versão que o trouxe.

### O que exige a 2.0

Remover ou renomear uma rota, um campo, um evento, um código de erro ou uma variável; mudar o tipo
ou o sentido de um deles; tornar obrigatório um campo opcional; mudar o funcionamento das chaves ou
da assinatura dos webhooks. Nada disso acontece dentro da `1.x`.

### Descontinuação

Quando algo vai sair, ele é marcado como **descontinuado** (*deprecated*) na referência e nas
novidades, junto com o que usar no lugar. Ele continua funcionando até a próxima versão maior e só
sai nela.

### Exceções

- **Segurança.** Uma correção pode recusar algo que era inseguro, mesmo numa versão de correção
  (por exemplo, um endereço de webhook que alcança uma rede privada). As novidades listam isso em
  *Segurança*.
- **WhatsApp e Meta.** O modo Web segue o protocolo do WhatsApp Web, e o modo Cloud API segue a
  plataforma da Meta. Quando eles mudam ou tiram um recurso, a API não consegue mantê-lo; as
  novidades dizem o que mudou e por quê.

## Quais versões recebem correções

Só a versão mais recente recebe correções, inclusive as de segurança. Como atualizar dentro de uma
versão maior é seguro, ficar na mais recente é o jeito de recebê-las. Veja
[Backup, restauração e atualização](17-backup-restore-upgrade.md) para saber como atualizar, e como
voltar.

## Banco de dados

Cada versão atualiza o banco ao iniciar. Atualizar para a frente é sempre suportado; voltar para uma
versão antiga depois de atualizar pode não ser (veja
[Voltar para a versão anterior](17-backup-restore-upgrade.md#voltar-para-a-versao-anterior)). Faça
um backup antes de atualizar.
