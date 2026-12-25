---
title: "Quem pode acessar um dispositivo"
weight: 35
slug: who-can-reach-a-device
source_hash: d72ad86ea289a764d77af324877d63ca61167c353b90b41512d8e22cb24f8d28
---
{{< toc >}}

Esta página explica quem pode acessar um dispositivo, como dar a um grupo de usuários acesso a um ou a muitos dispositivos e como ver por que
alguém pode acessar um dispositivo. Ela vale para o Procy hospedado e para servidores auto-hospedados.

## A resposta curta {#the-short-answer}

Uma pessoa pode acessar um dispositivo se uma destas condições for verdadeira:

1. Ela é **administradora** (membro do grupo de usuários `Administrators`). Os administradores acessam todos os dispositivos.
2. Um dos grupos de usuários dela está na **lista própria do dispositivo**.
3. Um dos grupos de usuários dela é permitido em um **grupo de dispositivos** em que o dispositivo está.

Isso decide quais dispositivos ela acessa. O que ela pode fazer ali vem das
[permissões de função](/docs/hosted/permissions-model/#function-permissions) dos grupos de usuários dela: um grupo de usuários só com
`tunnels` pode abrir túneis e áreas de trabalho remotas, mas não pode executar comandos. Em dispositivos que exigem
[solicitações de acesso](/docs/remote-access/access-requests/), quem não é administrador também precisa de uma aprovação a cada
vez.

Um dispositivo sem ninguém na própria lista, e que não está em nenhum grupo de dispositivos que permita um grupo de usuários, só pode ser acessado por administradores.

## Dar a um grupo de usuários acesso a um dispositivo {#give-a-user-group-access-to-one-device}

1. Abra o dispositivo. Na aba **Visão geral** dele, encontre o cartão **Acesso**.
2. Escolha **Conceder acesso** e selecione um ou mais grupos de usuários.
3. Salve.

Os membros desses grupos podem acessar o dispositivo na hora. Para retirar o acesso, remova o grupo de usuários da lista. Só
os administradores alteram a lista.

Use isto para um único dispositivo ou para alguns poucos. Para muitos dispositivos, use um grupo de dispositivos.

## Dar a um grupo de usuários acesso a muitos dispositivos {#give-a-user-group-access-to-many-devices}

Um [grupo de dispositivos](/docs/devices/client-groups/) (chamado de client group na API) é um conjunto nomeado de dispositivos. Um grupo de usuários
permitido em um grupo de dispositivos acessa todos os dispositivos dele, inclusive os que entrarem no grupo depois.

1. Abra **Configurações → Grupos de dispositivos** e escolha **Adicionar grupo**.
2. Escolha quais dispositivos pertencem a ele:
   - **Dispositivos escolhidos**: selecione dispositivos da lista.
   - **Dispositivos com tags**: todos os dispositivos com aquela tag, por exemplo `ci`.
   - **Regras personalizadas**: regras sobre o nome, o SO, os rótulos e mais (veja [Como as regras correspondem](#how-rules-match)).
3. Confira a **prévia**. Ela lista os dispositivos que correspondem neste momento e qual regra correspondeu em cada um.
4. Em **Grupos de usuários permitidos**, escolha os grupos de usuários que podem acessar esses dispositivos, por exemplo `support`.
5. Salve.

Você também pode fazer isso a partir do grupo de usuários: abra **Configurações → Grupos de usuários**, abra um grupo e escolha os grupos
de dispositivos em que ele é permitido.

Para adicionar um dispositivo a um grupo de dispositivos escolhidos, abra o dispositivo e escolha **Adicionar ao grupo** no cartão **Acesso** dele.
Isso só funciona para grupos de dispositivos escolhidos. Um grupo que seleciona dispositivos por regras recebe os dispositivos que atendem às
regras dele: para colocar um dispositivo em um grupo assim, altere as tags ou os rótulos do dispositivo, ou altere as regras do grupo.

## O lado do grupo de usuários {#the-user-groups-side}

Abra **Configurações → Grupos de usuários** e abra um grupo para ver tudo sobre ele em um só lugar:

- os **membros**, que os administradores podem alterar aqui;
- as **permissões**, que dizem o que os membros podem fazer nos dispositivos que acessam;
- os **grupos de dispositivos** em que ele é permitido, que os administradores podem alterar aqui;
- os **dispositivos que o listam** na própria lista;
- o **número de dispositivos** que ele acessa, por qualquer um dos caminhos.

Ao excluir um grupo de usuários, você vê antes onde ele é usado. Excluí-lo também o remove de todos os grupos de dispositivos e da
lista própria de cada dispositivo, para que um grupo criado depois com o mesmo nome não herde o acesso dele.

## Como as regras correspondem {#how-rules-match}

As regras de um grupo de dispositivos decidem quais dispositivos estão nele.

- Um dispositivo precisa atender a **todas** as regras (AND). Dentro de uma regra, basta **um** valor (OR). Por exemplo, a tag `ci` e a família
  de SO `linux*` selecionam dispositivos Linux com a tag `ci`.
- `*` é um curinga: `web-*` corresponde a `web-01` e `web-02`.
- A comparação não diferencia maiúsculas de minúsculas: `Linux` corresponde a `linux`.
- Uma regra de tag corresponde a dispositivos com **qualquer uma** das tags dela ou, se você escolher **todas**, só a dispositivos com cada uma delas.
- Uma regra de rótulo indica uma chave de rótulo e os valores que ela pode ter, por exemplo `site` = `lab-*`. O dispositivo precisa ter o rótulo,
  e o valor dele precisa corresponder a um dos valores.
- Um grupo **sem regras não corresponde a nenhum dispositivo**.
- **Remover uma regra amplia o grupo**: a regra deixa de limitá-lo, então mais dispositivos podem corresponder. Confira a prévia antes
  de salvar.

As regras podem usar o ID do cliente, o nome, o nome de host, o SO, a família do SO, a arquitetura, o kernel, os endereços IP, as tags, os rótulos, a versão
do cliente, a credencial de dispositivo com que ele se conecta e se ele está online. Um grupo que usa o estado online do dispositivo
dá e retira acesso conforme os dispositivos se conectam e se desconectam.

## O que o dispositivo informa e o que os administradores definem {#what-the-device-reports-and-what-administrators-set}

Alguns valores vêm do dispositivo a cada conexão: o **nome, o nome de host, o SO, os endereços e a versão do cliente**.
Alguém com um shell no dispositivo pode alterá-los.

Outros são mantidos pelo Procy e não podem ser alterados a partir do dispositivo:

- o **ID do cliente** e a **credencial de dispositivo** com que ele se conecta;
- as **tags e os rótulos**. O [arquivo de atributos](/docs/devices/attributes/) de um dispositivo novo os define na primeira conexão.
  Depois disso, você os altera no site ou pela API, online ou offline. Editar o arquivo no dispositivo não os altera
  mais.

Para grupos de dispositivos que dão acesso, e sobretudo para grupos que [exigem aprovação](/docs/remote-access/access-requests/),
use IDs de cliente, credenciais, tags ou rótulos, e não o que o dispositivo informa.

## Ver o porquê {#see-why}

**No dispositivo.** O cartão **Acesso** lista quem pode acessar o dispositivo e como:

- **Administradores**, sempre;
- cada grupo de usuários, com todos os caminhos pelos quais ele acessa o dispositivo: "na lista própria deste dispositivo" ou "pelo grupo de dispositivos `ci-runners`";
- se é preciso uma aprovação, de quem e por quanto tempo;
- os grupos de dispositivos em que o dispositivo está e, para cada um, quais regras corresponderam, por exemplo "tag `ci`";
- os grupos de dispositivos em que o dispositivo é mantido por solicitações de acesso, embora não corresponda mais a eles.

Quem não é administrador vê como ele mesmo acessa o dispositivo.

**Em um grupo de dispositivos.** A prévia do editor lista os dispositivos que correspondem, com os valores de regra que corresponderam. Quando uma alteração
removeria dispositivos do grupo, ela os lista antes de você salvar.

**Pela API.** `GET /api/v1/clients/{client_id}/access` retorna o mesmo que o cartão Acesso:

```shell
curl -s -u admin@example.com:$TOKEN https://procy.sh/api/v1/clients/web-01/access
```

```json
{
  "data": {
    "client_id": "web-01",
    "admins_only": false,
    "own_list": ["support"],
    "groups": [
      {
        "id": "ci-runners",
        "member": true,
        "held": false,
        "list_group": false,
        "rules": [
          { "rule": "tag", "operator": "or", "patterns": ["ci*"], "values": ["ci", "linux"],
            "matched": true, "matched_values": ["ci"] }
        ],
        "allowed_user_groups": ["dev"],
        "approval": null
      }
    ],
    "user_groups": [
      { "name": "dev", "via": [{ "kind": "client_group", "id": "ci-runners" }], "approval": null },
      { "name": "support", "via": [{ "kind": "device" }], "approval": null }
    ]
  }
}
```

`via` diz como um grupo de usuários acessa o dispositivo: `device` é a lista própria do dispositivo, `client_group` um grupo de dispositivos.
Os administradores recebem todos os grupos de dispositivos, inclusive aqueles em que o dispositivo não está, com as regras que não corresponderam. Os outros usuários recebem
só o que diz respeito aos próprios grupos de usuários, e `you` diz como eles acessam o dispositivo.

## Credenciais de dispositivo não são acesso {#device-credentials-are-not-access}

**Configurações → Credenciais de dispositivo** (client authentication IDs na API) lista as credenciais que os dispositivos usam para se conectar ao
Procy. Elas permitem que um dispositivo se conecte. Elas não decidem quem pode acessar o dispositivo: isso cabe à lista própria do dispositivo e aos grupos
de dispositivos dele. Veja [Instalar e executar um cliente Procy](/docs/devices/install-and-run-a-client/).

## Referência da API {#api-reference}

Troque `https://procy.sh` pelo endereço do seu próprio servidor se você usa auto-hospedagem. Veja
[Autenticação da API](/docs/api-and-cli/api-authentication/) para os tokens. Todos estes exigem um administrador, exceto
`GET /clients/{client_id}/access`.

| Endpoint | Faz |
| --- | --- |
| `POST /api/v1/clients/{client_id}/acl` | define a lista própria do dispositivo: `{"allowed_user_groups": ["support"]}` |
| `GET /api/v1/clients/{client_id}/access` | quem pode acessar o dispositivo e por quê |
| `GET`, `POST`, `PUT`, `DELETE /api/v1/client-groups` | grupos de dispositivos, veja [Grupos de dispositivos](/docs/devices/client-groups/) |
| `POST /api/v1/client-groups/preview` | os dispositivos a que determinadas regras correspondem, antes de salvar |
| `POST /api/v1/client-groups/{id}/clients` | adiciona um dispositivo a um grupo de dispositivos escolhidos |
| `DELETE /api/v1/client-groups/{id}/clients/{client_id}` | remove um dispositivo de um grupo de dispositivos escolhidos |
| `GET /api/v1/user-groups/{name}/access` | os membros, os grupos de dispositivos e os dispositivos de um grupo de usuários |
| `PUT /api/v1/user-groups/{name}/members` | define os membros de um grupo de usuários |
| `PUT /api/v1/user-groups/{name}/client-groups` | define os grupos de dispositivos em que um grupo de usuários é permitido |

`GET /api/v1/status` informa `capabilities.device_access` como `true` nos servidores que têm esses endpoints.
