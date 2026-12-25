---
title: "Migrar do OpenRPort"
weight: 120
slug: upgrading-from-openrport
source_hash: 36fd4a27c2e96580b0b51044ff23bc0feef5dca92aade34ad457d11f93e5d4b6
---

{{< toc >}}

Um servidor [OpenRPort](https://github.com/openrport/openrport) pode ser atualizado para o Procy no próprio lugar. Os binários, o arquivo de configuração e o diretório de dados mantêm os seus nomes (`rportd`, `rport`, `/etc/rport/rportd.conf`), e o Procy migra os bancos de dados SQLite na primeira inicialização.

## O que continua compatível {#what-stays-compatible}

* **Clientes.** Os clientes OpenRPort (testados com a 0.9.14) se conectam a um servidor Procy sem alterações, e os túneis, comandos, scripts e envios de arquivos deles continuam funcionando. Você não precisa atualizar os clientes ao mesmo tempo que o servidor. Um cliente Procy também se conecta a um servidor OpenRPort.
* **Dados.** Clientes, credenciais de clientes, usuários e grupos, túneis salvos, agendamentos, client groups, histórico de jobs, comandos e scripts salvos e o cofre são todos mantidos. Os tokens de API e as sessões de login continuam válidos.
* **Configuração.** Todas as configurações do OpenRPort continuam sendo aceitas. Alguns valores agora são recusados ou exigem uma configuração adicional; veja [alterações na configuração](#config-changes).

## Atualizar o servidor {#upgrade-the-server}

1. Pare o servidor: `sudo systemctl stop rportd`.
2. **Faça backup do diretório de dados** (`data_dir` no `rportd.conf`, normalmente `/var/lib/rport`). O Procy migra os bancos de dados, e o OpenRPort não consegue abri-los depois, então o backup é a sua única forma de voltar.
3. Baixe `rportd_<version>_linux_x86_64.tar.gz` da [versão mais recente](https://github.com/pohcee/procy-server/releases/latest) e substitua o binário `rportd` (normalmente `/usr/local/bin/rportd`).
4. Inicie o servidor: `sudo systemctl start rportd`. Os clientes se reconectam sozinhos, e os túneis deles voltam.
5. Se ele não iniciar, verifique o log (`journalctl -u rportd`). Cada erro de configuração indica a configuração a que se refere; veja [alterações na configuração](#config-changes).

A interface web do OpenRPort não é testada com o Procy. Instale a [interface web do Procy](/docs/self-hosting/web-ui/) no lugar dela.

## Alterações na configuração {#config-changes}

### Valores de exemplo são recusados {#example-values-are-refused}

O Procy não inicia com os valores de exemplo da configuração de exemplo:

| Configuração | Valor recusado |
| ------- | ------------- |
| `[server] key_seed` | `<YOUR_SEED>` |
| `[server] auth` | `clientAuth1:1234` |
| `[api] auth` | `admin:foobaz` |
| `[api] jwt_secret` | `<YOUR_SECRET>`, o valor de exemplo da documentação, ou qualquer coisa com menos de 16 caracteres |

Se o seu servidor ainda usa algum desses, você precisa de novos valores, e duas das alterações atingem os seus clientes:

* **Um novo `key_seed` dá ao servidor uma nova impressão digital.** Atualize `fingerprint` no `rport.conf` de cada cliente, ou os clientes se recusarão a se conectar com `ssh: handshake failed: invalid fingerprint`.
* **Novas credenciais de clientes** em `[server] auth` significam atualizar `auth` no `rport.conf` de cada cliente.

Para o `jwt_secret`, você também pode excluir a linha. O Procy então gera um segredo e o salva no diretório de dados, o que desconecta todo mundo uma vez.

### A autenticação por cabeçalho exige proxies confiáveis {#header-authentication-needs-trusted-proxies}

Se você faz o login dos usuários por meio de um proxy reverso com `[api] auth_header`, liste os endereços dos proxies em `[api] trusted_proxies`, por exemplo `trusted_proxies = ["127.0.0.1"]`. O Procy não inicia sem isso. Além disso:

* Usuários desconhecidos não são criados no primeiro login, a menos que você defina `create_missing_users = true`. O OpenRPort os criava sempre que a autenticação por cabeçalho estava ativada.
* Os usuários criados dessa forma não recebem nenhum grupo, a menos que você defina `default_user_group`. O OpenRPort os colocava em Administradores.

### Endereços IP dos clientes atrás de um proxy reverso {#client-ip-addresses-behind-a-reverse-proxy}

O Procy só lê o `X-Forwarded-For` dos endereços em `[api] trusted_proxies`. Se a API estiver atrás de um proxy reverso e essa configuração estiver vazia, o servidor inicia, mas o log de auditoria, as sessões e os bloqueios de login registram o endereço do proxy em vez do endereço do usuário. Adicione o proxy a `trusted_proxies`.

## Alterações nas permissões {#permission-changes}

### Os usuários de `auth` ou `auth_file` agora são somente administradores {#users-from-auth-or-auth_file-are-now-admin-only}

O OpenRPort permitia que usuários fora do grupo Administradores executassem comandos, abrissem túneis e lessem o cofre quando esses usuários vinham de `[api] auth` ou de `auth_file`, que não conseguem armazenar permissões de grupo. O Procy recusa isso. Somente os Administradores podem usar comandos, scripts, túneis, o cofre e agendamentos, e o servidor registra um aviso na inicialização.

Se você tiver usuários que não são administradores, mova-os para um [banco de dados de usuários](/docs/self-hosting/user-authentication/) com `auth_group_details_table`, onde você pode dar aos grupos deles as permissões de que precisam. A alternativa é adicioná-los a Administradores.

### Comandos e scripts compartilham uma única permissão {#commands-and-scripts-share-one-permission}

A permissão separada `scripts` deixou de existir. Um grupo que pode executar comandos também pode executar scripts. Os clientes continuam aplicando as suas próprias configurações, então um cliente com os scripts remotos desativados continua recusando scripts.

## Outras diferenças {#other-differences}

* **O pareamento é integrado.** Os comandos de uma linha de "Instalar cliente" não usam mais o pairing.openrport.io. Ative o [pareamento](/docs/devices/client-pairing/) do próprio Procy com a seção `[pairing]`.
* **Itens integrados da biblioteca.** Na primeira inicialização, o Procy adiciona alguns itens à biblioteca de comandos e scripts, como atualizações do cliente e atualizações do sistema operacional.
* **Postgres.** O SQLite continua sendo o padrão. Para passar para o Postgres depois, veja [Postgres e clusters](/docs/self-hosting/postgres/).
