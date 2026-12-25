---
title: "Cofre: senhas e segredos compartilhados"
weight: 50
slug: vault
source_hash: 74aebd628918ca65a5988a008773f81d6cb5a48e0e37a6f69087cfa5e1b56730
---
{{< toc >}}

O cofre guarda senhas, chaves e anotações no servidor, criptografadas, para que a sua equipe possa compartilhá-las sem ficar copiando
de um lado para outro. Uma entrada pode pertencer a um dispositivo ou ser global, e pode ser restrita a um grupo de usuários. Esta página vale
para o Procy hospedado e para servidores auto-hospedados; só o [desbloqueio](#self-hosted-initialize-unlock-and-lock) é diferente.

* **Procy hospedado:** o cofre está pronto para uso. As entradas de cada organização são criptografadas com a chave própria da
  organização; não há frase secreta, e o cofre nunca fica bloqueado.
* **Auto-hospedado:** um administrador define uma frase secreta uma vez e desbloqueia o cofre com ela depois de cada reinicialização do
  servidor (a menos que o servidor use um provedor de chaves; veja abaixo).

O seu grupo de usuários precisa da permissão **vault** (veja [permissões](/docs/hosted/permissions-model/)).

## Usar o cofre na interface web {#use-the-vault-in-the-web-interface}

Abra **Configurações → Cofre**. As entradas ficam agrupadas em entradas globais e entradas por dispositivo.

Clique em **Adicionar entrada** e preencha:

**Chave**
: Um nome para a entrada, como `senha de admin do roteador`.

**Tipo**
: `secret` (padrão), `text`, `string` ou `markdown`. O tipo diz à interface como mostrar o valor.

**ID do cliente (opcional)**
: O dispositivo a que a entrada pertence. Deixe vazio para uma entrada global.

**Grupo de usuários obrigatório (opcional)**
: Se definido, só os membros desse grupo de usuários podem ler, alterar ou excluir o valor.

**Valor**
: O segredo em si. Só este campo é criptografado; a chave, o ID do cliente e os outros campos são armazenados em texto
  puro, então não coloque segredos neles.

Use o menu ao lado de uma entrada para vê-la, editá-la ou excluí-la.

{{< hint type=tip >}}
Para logins SSH e de área de trabalho remota, use as [credenciais](/docs/remote-access/terminal/#credentials) do dispositivo em vez
de entradas do cofre: assim as pessoas podem usar uma senha sem vê-la. Para uma chave que só você usa, veja [as suas próprias chaves
SSH](/docs/remote-access/terminal/#your-own-ssh-keys), que também são criptografadas com a chave do cofre. Uma entrada `ssh-user`
ainda funciona em dispositivos sem credencial SSH. `procy-metadata` imprime todas as entradas do cofre de um dispositivo.
{{< /hint >}}

## Usar o cofre pela API {#use-the-vault-through-the-api}

Os exemplos usam um [token de API](/docs/api-and-cli/api-authentication/) e o Procy hospedado:

```shell
export PROCY=https://procy.sh/api/v1
export CREDS='you@example.com:<api-token>'
```

Adicionar uma entrada:

```shell
curl -s -u "$CREDS" -X POST "$PROCY/vault" \
  -H 'Content-Type: application/json' \
  --data-raw '{
    "client_id": "client123",
    "required_group": "",
    "key": "asset-tag",
    "value": "A-1042",
    "type": "string"
  }' | jq
```

A resposta contém o `id` da nova entrada.

Listar as entradas (sem os valores):

```shell
curl -s -g -u "$CREDS" "$PROCY/vault?filter[client_id]=client123&sort=key" | jq
```

Ler uma entrada com o valor descriptografado:

```shell
curl -s -u "$CREDS" "$PROCY/vault/5" | jq
```

```json
{
  "data": {
    "id": 5,
    "client_id": "client123",
    "required_group": "",
    "key": "asset-tag",
    "value": "A-1042",
    "type": "string",
    "created_at": "2026-11-25T09:46:07Z",
    "created_by": "you@example.com",
    "updated_at": "2026-11-25T09:46:07Z",
    "updated_by": "you@example.com"
  }
}
```

Altere uma entrada com `PUT /vault/{id}` e o corpo completo (todos os campos, como ao adicioná-la) e exclua uma com
`DELETE /vault/{id}`.

As listas podem ser ordenadas e filtradas por `id`, `client_id`, `created_by`, `created_at` e `key`, por exemplo
`?sort=-created_at` (mais recentes primeiro) ou `?filter[key]=one,two` (qualquer uma das chaves). Com o curl, passe `-g` para que os colchetes
não sejam tratados como padrões.

## Fazer backup do cofre {#back-up-the-vault}

Se a chave do cofre se perder (em servidores auto-hospedados: a frase secreta), os valores dele não podem ser lidos. Mantenha um backup dos
valores, por exemplo com este script. Ele precisa do token de API de um membro de um grupo que possa ler todas as entradas.

```bash
#!/bin/sh
set -e
PROCY=https://procy.sh/api/v1
CREDS='you@example.com:<api-token>'
DIR=./vault-backup
mkdir -p "$DIR"
for ID in $(curl -sf -u "$CREDS" "$PROCY/vault" | jq -r '.data[].id'); do
  curl -sf -u "$CREDS" "$PROCY/vault/$ID" -o "$DIR/$ID.json"
done
tar czf vault-backup.tar.gz "$DIR"
# remove as cópias em texto puro
find "$DIR" -type f -exec shred -u {} \;
rm -rf "$DIR"
```

O arquivo compactado contém os valores em texto puro. Guarde-o criptografado.

## Auto-hospedado: inicializar, desbloquear e bloquear {#self-hosted-initialize-unlock-and-lock}

**Só auto-hospedado.** Em um servidor autônomo, o cofre é protegido por uma frase secreta de 4 a 32 bytes. O servidor guarda
a frase secreta só na memória, então o cofre fica **bloqueado** depois de cada reinicialização até um administrador desbloqueá-lo. Se a
frase secreta se perder, os valores se perdem junto.

Na interface web, **Configurações → Cofre** mostra **Inicializar o cofre** na primeira vez (digite e repita a
frase secreta), **Desbloquear o cofre** quando ele está bloqueado e **Bloquear cofre** enquanto está desbloqueado. Pela API
(só administradores):

```shell
# status: "init" é "uninitialized" ou "setup-completed", "status" é "locked" ou "unlocked"
curl -s -u admin:$PASSWORD https://procy.example.com/api/v1/vault-admin | jq

# inicializar, uma única vez
curl -s -u admin:$PASSWORD -X POST https://procy.example.com/api/v1/vault-admin/init \
  -H 'Content-Type: application/json' --data-raw '{"password": "<VAULT_PASSPHRASE>"}'

# desbloquear depois de uma reinicialização
curl -s -u admin:$PASSWORD -X POST https://procy.example.com/api/v1/vault-admin/sesame \
  -H 'Content-Type: application/json' --data-raw '{"password": "<VAULT_PASSPHRASE>"}'

# bloquear
curl -s -u admin:$PASSWORD -X DELETE https://procy.example.com/api/v1/vault-admin/sesame
```

Faça backup do banco de dados do cofre, no diretório de dados do servidor, junto com a frase secreta.

Um servidor com Postgres pode, em vez disso, proteger o cofre com um provedor de chaves, `[vault] key_provider = "kms"` (Cloud KMS)
ou `"local"` (um arquivo de chave): cada tenant recebe a própria chave, não há frase secreta, e o cofre nunca fica bloqueado. A
interface web então oculta os formulários de frase secreta. Veja [o cofre no Postgres](/docs/self-hosting/postgres/#the-vault).
