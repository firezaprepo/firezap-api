# Security Policy

**English** · [Português](#política-de-segurança)

## Reporting a vulnerability

Please **do not open a public issue** for security problems.

Report it privately through
[GitHub Security Advisories](https://github.com/firezaprepo/firezap-api/security/advisories/new),
with the steps to reproduce and the version affected. We will acknowledge the report and keep you
updated until a fix is released.

## Supported versions

Until v1.0, only the latest release receives security fixes. A fix comes out as a new version,
with a [release](https://github.com/firezaprepo/firezap-api/releases) that says what it fixes;
the Docker image `latest` follows `main`. To update, see
[Backup, restore and upgrade](https://github.com/firezaprepo/firezap-api/blob/main/internal/docsite/guides/en/17-backup-restore-upgrade.md). From v1.0 on, the support
policy for older versions will be written here.

## What CI checks

Every push, every pull request and, for the security job, every Monday:

- `govulncheck`: known vulnerabilities in Go and in the dependencies that the code reaches;
- `gitleaks`: secrets in the whole git history. Only the made-up values of the docs are allowed,
  in `.gitleaks.toml`;
- tests, `go vet` and `gofmt`.

No image and no release is published unless they pass. The GitHub Actions are pinned by commit.

---

# Política de segurança

## Como reportar uma vulnerabilidade

Por favor, **não abra uma issue pública** para problemas de segurança.

Reporte em particular pelo
[GitHub Security Advisories](https://github.com/firezaprepo/firezap-api/security/advisories/new),
com os passos para reproduzir e a versão afetada. Confirmaremos o recebimento e manteremos você
informado até a correção ser publicada.

## Versões com suporte

Até a v1.0, só a versão mais recente recebe correções de segurança. Cada correção sai numa versão
nova, com uma [release](https://github.com/firezaprepo/firezap-api/releases) que diz o que ela
corrige; a imagem Docker `latest` acompanha a `main`. Para atualizar, veja
[Backup, restauração e atualização](https://github.com/firezaprepo/firezap-api/blob/main/internal/docsite/guides/pt-BR/17-backup-restore-upgrade.md). A partir da v1.0, a
política para versões antigas será escrita aqui.

## O que o CI confere

A cada push, a cada pull request e, no caso da verificação de segurança, toda segunda-feira:

- `govulncheck`: vulnerabilidades conhecidas no Go e nas dependências que o código alcança;
- `gitleaks`: segredos em todo o histórico do git. Só os valores inventados da documentação são
  liberados, em `.gitleaks.toml`;
- testes, `go vet` e `gofmt`.

Nenhuma imagem e nenhuma release é publicada sem que eles passem. As GitHub Actions são fixadas
pelo commit.
