---
title: "Referência da API REST"
weight: 30
slug: api-reference
source_hash: fb07f91e4f08aaca48907d9d4b36ea4b127db108f9731ab6e0870ef61738603e
---

Tudo o que a interface web faz passa pela API REST do Procy, então você também pode automatizar. A referência completa de
endpoints, parâmetros e respostas é gerada a partir da descrição OpenAPI:

{{< button href="/docs/api/" >}}Abrir a referência da API{{< /button >}}

## Noções básicas {#basics}

**URL base**
: `https://procy.sh/api/v1` no Procy hospedado. Em um servidor auto-hospedado, `https://<your server>/api/v1`.

**Autenticação**
: Autenticação HTTP básica com o seu nome de usuário e um [token de API](/docs/api-and-cli/api-authentication/). No Procy
  hospedado, o nome de usuário é o endereço de e-mail com que você entra. Um token age na organização em que foi criado.

**Formato**
: Requisições e respostas são em JSON, exceto envios de arquivos (formulário multipart). Os resultados ficam em `data`, e as listas também trazem
  `meta.count`; os erros vêm como uma lista em `errors`, cada um com `code`, `title` e `detail`.

**Listas**
: A maioria dos endpoints de lista aceita `sort=<field>` (`-<field>` para ordem decrescente), `filter[<field>]=<value>` (separe
  valores com vírgula para corresponder a qualquer um deles) e `page[limit]` / `page[offset]`. Com o curl, passe `-g` para que os colchetes sejam enviados
  como estão.

**Saída ao vivo**
: Comandos, scripts, itens da biblioteca e envios também têm endpoints WebSocket em `/api/v1/ws/` que transmitem os
  resultados à medida que os dispositivos os informam.

**Limites**
: Por padrão, o corpo das requisições é limitado a 10 KB (envios de arquivos a 10 MB). Depois de várias tentativas de login malsucedidas, o servidor
  responde `429` por um tempo.

```shell
curl -s -u 'you@example.com:<api-token>' https://procy.sh/api/v1/clients | jq '.data[].name'
```

## Por onde começar {#where-to-start}

| Tarefa | Guia |
| --- | --- |
| Abrir, listar e fechar túneis | [Gerenciar túneis](/docs/remote-access/managing-tunnels/#manage-tunnels-through-the-api) |
| Executar comandos nos dispositivos | [Executar comandos](/docs/automation/command-execution/#run-through-the-api) |
| Itens da biblioteca e scripts | [Scripts e a biblioteca](/docs/automation/scripts/#library-entries-through-the-api) |
| Agendamentos | [Agendamentos](/docs/automation/schedules/#schedules-through-the-api) |
| Enviar arquivos | [Enviar arquivos](/docs/automation/file-reception/#send-a-file-through-the-api) |
| Itens do cofre | [Cofre](/docs/automation/vault/#use-the-vault-through-the-api) |
| Cópias para o armazenamento em nuvem e unidades na nuvem | [Armazenamento em nuvem](/docs/remote-access/cloud-storage/#through-the-api) |
| Backups de dispositivos | [Backups](/docs/devices/backups/#through-the-api) |
| Armazenamento compartilhado e solicitação de recursos ativados pelo operador | [Armazenamento compartilhado](/docs/remote-access/shared-storage/#through-the-api) |
| A partir do shell | [procy-cli](/docs/api-and-cli/cli/) |
