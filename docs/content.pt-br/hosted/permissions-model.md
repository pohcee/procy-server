---
title: "Modelo de permissões e controle de acesso"
weight: 40
slug: "permissions-model"
source_hash: 66d0b21225c17db40d2f198245c31d6cb0cbe020b5def7f8cc0248a9b7606a3f
---
{{< toc >}}

Esta página explica quem pode fazer o quê no Procy. Ela vale para o Procy hospedado e para servidores auto-hospedados. Um usuário precisa de duas
coisas para trabalhar em um dispositivo: uma **permissão** para a função (por exemplo, túneis) vinda de um dos grupos de usuários dele, e
**acesso ao dispositivo**, concedido por dispositivo ou por meio de um grupo de dispositivos. Os administradores não precisam de nenhum dos dois. Veja
o quadro completo em [Quem pode acessar um dispositivo](/docs/devices/who-can-reach-a-device/).

![O modelo de permissões: os administradores podem fazer tudo; os outros usuários precisam de uma permissão de função vinda de um dos grupos de usuários e de acesso ao cliente, por cliente ou por grupo de clientes](/docs/images/procy-permissions.svg)

## Administradores {#administrators}

Os membros do grupo de usuários **Administradores** podem fazer tudo, em todos os dispositivos. Só os administradores gerenciam usuários,
grupos de usuários, credenciais de dispositivo, grupos de dispositivos, faturamento, uso e as configurações da organização.

## Permissões de função {#function-permissions}

Um usuário que não é administrador não pode fazer nada até que um dos grupos de usuários dele conceda permissões. Você as define em
**Configurações → Grupos de usuários** ou com a API `/user-groups` (veja [Usuários e grupos de usuários](/docs/hosted/users/)).

| Permissão | Permite ao usuário |
| --- | --- |
| `commands` | executar comandos e scripts nos dispositivos e usar a biblioteca de scripts |
| `tunnels` | abrir e fechar túneis, e abrir um [terminal](/docs/remote-access/terminal/), entrando com as próprias chaves SSH ou com as credenciais salvas do dispositivo sem vê-las, incluindo o [painel de arquivos](/docs/remote-access/terminal/#files) dele, ou uma [área de trabalho remota](/docs/remote-access/remote-desktop/), ou [mapear uma unidade](/docs/remote-access/drives/), com as credenciais salvas |
| `scheduler` | criar e alterar agendamentos, exceto agendamentos de backups, que são para administradores |
| `uploads` | enviar arquivos aos dispositivos |
| `vault` | ler e usar o cofre, e ver e gerenciar as credenciais salvas dos dispositivos |
| `monitoring` | ver os dados de monitoramento |
| `auditlog` | ler o log de auditoria |
| `recordings` | listar e reproduzir [terminais e áreas de trabalho remotas gravados](/docs/remote-access/session-recording/) dos dispositivos que o membro pode acessar (excluí-los e ativar a gravação fica a cargo dos administradores) |

As [suas próprias chaves SSH](/docs/remote-access/terminal/#your-own-ssh-keys) não precisam de permissão, e nenhuma permissão dá acesso
às chaves de outra pessoa, nem mesmo aos administradores.

Um usuário recebe todas as permissões de todos os grupos de que participa. As permissões só se somam: um segundo grupo não pode tirar
o que um primeiro concede.

## Armazenamento em nuvem {#cloud-storage}

O [armazenamento em nuvem](/docs/remote-access/cloud-storage/) e os [backups](/docs/devices/backups/) não têm permissão
própria:

| O quê | Quem |
| --- | --- |
| Ver as cópias e unidades na nuvem de um dispositivo, e o estado delas | todos que podem acessar o dispositivo |
| Adicionar, alterar, executar, pausar, continuar e excluir cópias e unidades na nuvem | administradores |
| Ver os locais de armazenamento | administradores |
| Adicionar, alterar, verificar e excluir locais de armazenamento | administradores com a permissão `vault`, porque a chave fica no cofre |
| Ver os backups de um dispositivo, as execuções deles e os backups copiados | todos que podem acessar o dispositivo |
| Adicionar, alterar, executar, pausar, aceitar e excluir backups | administradores |
| Criar e alterar agendamentos do tipo **Backup** | administradores |

Toda alteração fica no log de auditoria.

### Armazenamento compartilhado {#shared-storage}

O [armazenamento compartilhado](/docs/remote-access/shared-storage/) também usa grupos de usuários, com regras de pasta
próprias:

| O quê | Quem |
| --- | --- |
| Ver o nome dele e o próprio acesso; ver as próprias unidades abertas | todos |
| Abri-lo como unidade (`procy mount shared`) | administradores (leem e gravam tudo) e membros de um grupo de usuários a que uma regra dá uma pasta |
| Ativá-lo ou desativá-lo, escolher onde fica, alterar as regras, restaurar arquivos excluídos, ver e desconectar as unidades abertas | administradores |
| Pedir o armazenamento do Procy aos operadores do Procy | administradores |
| Cópias e unidades na nuvem de dispositivos nele | administradores, como em todo local de armazenamento |

## Acesso a dispositivos {#device-access}

As permissões de função dizem o que um usuário pode fazer, não em quais dispositivos. Um usuário também precisa de acesso ao dispositivo. Há
duas formas de concedê-lo, e elas se somam.

### Por dispositivo {#per-device}

Abra o dispositivo e escolha **Conceder acesso** no cartão **Acesso** dele (aba Visão geral). Os membros dos grupos de usuários que estão na
lista do dispositivo podem acessá-lo. Pela API, envie a lista inteira para `POST /api/v1/clients/{client_id}/acl`:

```json
{ "allowed_user_groups": ["Operators", "Support"] }
```

### Por grupo de dispositivos {#per-client-group}

Um [grupo de dispositivos](/docs/devices/client-groups/) (um client group na API) é um conjunto nomeado de dispositivos, escolhidos um a
um ou por regras, como tags ou o sistema operacional. Dê aos grupos de usuários acesso ao grupo de dispositivos, e os membros deles podem
acessar todos os dispositivos do grupo,
inclusive os dispositivos que entrarem no grupo depois. Normalmente esta é a forma mais fácil de gerenciar o acesso a muitos dispositivos.

Defina os grupos de usuários permitidos ao criar ou editar um grupo de dispositivos em **Configurações → Grupos de dispositivos**, a partir do grupo
de usuários em **Configurações → Grupos de usuários**, ou no campo `allowed_user_groups` da API `/client-groups`.

Uma lista vazia significa **somente administradores**, tanto em um dispositivo quanto em um grupo de dispositivos. Um dispositivo sem ninguém na própria lista,
e que não está em nenhum grupo de dispositivos que permita um grupo de usuários, só pode ser acessado por administradores. O cartão **Acesso** do dispositivo
mostra quem pode acessá-lo e por quê.

## Exemplo {#example}

Você quer que a sua equipe de suporte abra sessões de área de trabalho remota nas estações de trabalho dos clientes, mas não execute comandos.

1. Crie um grupo de usuários `Support` só com a permissão `tunnels`.
2. Crie um grupo de dispositivos `workstations` para os dispositivos com a tag `workstation` e permita `Support` nele.
3. Adicione as pessoas do suporte a `Support`.

Agora elas podem abrir túneis para as estações de trabalho, e nada mais.

## Auto-hospedado: onde as permissões ficam armazenadas {#self-hosted-where-permissions-are-stored}

Em um servidor auto-hospedado, as permissões dos grupos ficam na tabela `group_details` do
[banco de dados de usuários](/docs/self-hosting/user-authentication/#database) (`auth_group_details_table`).

{{< hint type=important title="Negado por padrão" >}}
Sem uma tabela `group_details`, por exemplo com um `auth_file` JSON ou um único usuário fixo, as permissões não podem ser
avaliadas. Nesse caso, só os membros de `Administrators` podem usar essas funções, e os outros usuários recebem "403 Forbidden".
O `rportd` registra um aviso sobre isso na inicialização.
{{< /hint >}}
