---
title: "Postgres e clusters (prévia)"
weight: 60
slug: postgres
source_hash: 59d229e863dce55e00b25760e45a42fd429e7e61265d1507aed0927edc4401e6
---
{{< toc >}}

Guarde os dados de um servidor auto-hospedado no Postgres em vez do SQLite e execute vários servidores (*nós*) sobre um único banco de dados
compartilhado. É nisso que o [procy.sh](https://procy.sh) roda. Você precisa disso para
[organizações](/docs/self-hosting/multi-tenancy/), cadastro por conta própria, [políticas de
login único](/docs/self-hosting/oidc/), [uso e faturamento](/docs/self-hosting/payment-provider/) e clusters. Um
único servidor para uma equipe não precisa de nada disso: sem uma seção `[storage]`, o servidor continua usando os arquivos
SQLite dele.

{{< hint type=caution title="Prévia" >}}
O armazenamento em Postgres e os clusters são novos. Teste as atualizações primeiro em uma cópia do seu banco de dados.
{{< /hint >}}

## O que muda {#what-changes}

Com `[storage] backend = "postgres"`, todos os dados ficam no Postgres: usuários, tokens de API, sessões, credenciais de cliente,
clientes, tarefas, agendamentos, a biblioteca, o cofre, o log de auditoria, dados de monitoramento e notificações. O diretório de dados
ainda guarda arquivos de execução, como os envios (e, em um processo de dispositivos, a caixa de saída dele).

* **Tenants.** Cada linha pertence a um tenant (uma organização). Um servidor para uma única organização guarda tudo no
  tenant `default`. A segurança em nível de linha (row-level security) do Postgres mantém os tenants separados, além das verificações próprias do servidor.
* **Usuários e credenciais de cliente** ficam armazenados no Postgres. As configurações `auth`, `auth_file` e `auth_table` de
  `[server]`, as configurações `auth`, `auth_file`, `auth_user_table`, `auth_group_table` e `auth_group_details_table`
  de `[api]` e a seção `[database]` são recusadas. O login por cabeçalho de proxy (`auth_header`) e o `[plus-oauth]` não
  são suportados. Gerencie os usuários com `rportd user`, `rportd org`, a interface ou a API.
* **As credenciais de cliente são armazenadas como hash** (argon2id): a senha é mostrada uma vez, na criação.
* **Privilégio mínimo.** O servidor se conecta como uma *função de aplicação* (application role) que não é dona das tabelas e não é
  superusuário; caso contrário, ele se recusa a iniciar, porque a segurança em nível de linha não se aplicaria. Um *dono do schema* separado executa
  as migrações.
* **Sem migrações automáticas.** Execute `rportd migrate` depois de cada atualização.
* **Segredos compartilhados.** Com a API ativada, `[api] jwt_secret` é obrigatório (ele não é gerado em `data_dir`, porque
  todos os nós precisam assinar e verificar os tokens com o mesmo segredo). Defina também `[server] key_seed`: sem ele, a
  impressão digital muda a cada inicialização.
* **Cofre.** O cofre com frase secreta é recusado; use chaves `kms` ou `local` (veja [O cofre](#the-vault)).

## Configurar o banco de dados {#set-up-the-database}

O servidor é testado com o Postgres 17. Crie um dono do schema, uma função de aplicação e um banco de dados:

```sql
CREATE ROLE rport_owner LOGIN PASSWORD '…';
CREATE ROLE rport_app LOGIN PASSWORD '…' NOSUPERUSER NOBYPASSRLS;
CREATE DATABASE rport OWNER rport_owner;
```

Se você for executar [processos de dispositivos](#node-roles), crie também um login de dispositivos. Ele não pode ser membro de nenhuma função:

```sql
CREATE ROLE rport_device LOGIN PASSWORD '…' NOSUPERUSER NOBYPASSRLS;
```

Depois, configure o servidor:

```toml
[storage]
  backend = "postgres"
  ## A função de aplicação. Ou dsn_file = "/etc/rport/postgres-dsn", um arquivo que contém a URL.
  dsn = "postgres://rport_app:…@db.example.com:5432/rport?sslmode=require"
  ## "all" (padrão): API e listener de clientes; "api": só a API; "device": só o listener de clientes.
  role = "all"
  ## Conexões que este processo abre no máximo (padrão 20). A soma de todos os processos precisa ficar abaixo do
  ## max_connections do banco de dados, com algumas de sobra para as migrações.
  max_open_conns = 20

[server]
  key_seed = "…"

[api]
  ## Obrigatório no Postgres; o mesmo em todos os nós (openssl rand -hex 32).
  jwt_secret = "…"

[vault]
  key_provider = "local"
  local_key_file = "/etc/rport/vault.key"

[cluster]
  ## O nome deste nó entre os nós que compartilham o banco de dados. Padrão: o nome do host.
  #node_id = "node-1"
```

O `node_id` tem até 63 letras, dígitos, `.`, `_` ou `-`, começando com uma letra ou um dígito. Se o nome do host não for um id de nó
válido (ou não puder ser lido), defina-o, ou o servidor se recusa a iniciar.

Crie o schema como o dono e conceda às funções o que elas precisam:

```shell
rportd migrate -c /etc/rport/rportd.conf \
  --dsn 'postgres://rport_owner:…@db.example.com:5432/rport?sslmode=require' \
  --grant-to rport_app --grant-device-to rport_device
```

Omita `--grant-device-to` se você não tiver login de dispositivos. Executar `rportd migrate` de novo diz `nothing to migrate`.

Adicione o primeiro usuário e inicie o servidor:

```shell
rportd user add -c /etc/rport/rportd.conf -u admin -g Administrators
rportd -c /etc/rport/rportd.conf
```

Para operar várias organizações, crie-as e crie os administradores delas com `rportd org`; veja
[organizações](/docs/self-hosting/multi-tenancy/).

## Atualizações {#upgrades}

Depois de instalar uma nova versão, execute o mesmo comando `rportd migrate`, com `--grant-to` e `--grant-device-to`,
antes de iniciar a nova versão. As novas versões adicionam tabelas e funções sobre as quais as funções de banco precisam de direitos; um nó cuja função
não os tenha se recusa a iniciar (ou um recurso falha) com uma mensagem que indica a correção. Executá-lo duas vezes não causa nenhum dano.

Em um cluster, atualize os processos de dispositivos antes dos processos de API: um processo de API pode precisar de algo de um processo
de dispositivos que os mais antigos não oferecem, como as conexões do
[terminal no navegador](/docs/remote-access/terminal/) e da [área de trabalho remota](/docs/remote-access/remote-desktop/).

A partir da 0.34, os [túneis entre dispositivos](/docs/remote-access/tunnels-between-devices/) ficam ativados sem nenhuma configuração. A função
de dispositivos precisa de direitos sobre as funções que vieram com eles na 0.33, que o mesmo comando `rportd migrate` concede. Sem
eles, um processo de dispositivos inicia, não serve túneis entre dispositivos e avisa isso uma vez no log. Enquanto alguns nós ainda rodam uma
versão mais antiga, ou estão com eles desativados, esses túneis não funcionam para os dispositivos conectados a esses nós. Todo o resto
funciona.

As [solicitações de acesso](/docs/remote-access/access-requests/) precisam de todos os nós na nova versão e dos direitos da função de dispositivos sobre
`device_access_policies(text)` e `device_access_gating(text, text, text[])`, que o mesmo comando `rportd migrate`
concede: por meio delas, os processos de dispositivos leem quais dispositivos precisam de aprovação, para recusar portas públicas a eles, e registram a quais
grupos de clientes que exigem aprovação cada dispositivo corresponde quando se conecta. Até lá, o servidor se recusa a ativar as solicitações
de acesso.

### Atualizar para a 0.52 {#upgrading-to-052}

A 0.52 adiciona as [conexões diretas](/docs/devices/direct-connections/). O `rportd migrate` adiciona as tabelas `direct_connections`,
`direct_devices` e `direct_reports`, a coluna `path` a `doors` e a `tunnel_connections`, e uma nova versão de
`ingest_tunnel_connections`. A função de dispositivos precisa de direitos sobre duas funções novas, `device_entry_doors_path(text, text)` e
`device_door_path(text, text)`: execute o comando com `--grant-device-to`, como sempre.

Atualize primeiro os processos de dispositivos. Até que todos os nós rodem a 0.52, um nó anterior a ela manda as conexões dos túneis
entre dispositivos pelo servidor, e não manda nenhuma de um túnel que vai somente diretamente. As conexões diretas precisam de
`stun_servers` na [seção `[direct]`](/docs/devices/direct-connections/#on-your-own-server) de todos os nós.

### Voltar da 0.52 para a 0.51 {#going-back-from-052-to-051}

Um processo de dispositivos da 0.51 se recusa a iniciar enquanto a função de banco de dados dele puder executar funções que ele não
conhece, com uma mensagem que as nomeia. Antes que o primeiro nó volte, retire esses direitos, como dono das funções ou como
superusuário. Coloque o nome da sua função de dispositivos no lugar de `procy_device`:

```sql
REVOKE EXECUTE ON FUNCTION device_entry_doors_path(text, text), device_door_path(text, text) FROM procy_device;
```

Depois coloque a versão antiga em um nó depois do outro. Para avançar de novo, execute o `rportd migrate` com `--grant-device-to`.

A partir daí, os túneis que vão diretamente quando possível passam pelo servidor. Os túneis que vão somente diretamente, e os de
páginas web, param. As configurações ficam e voltam a funcionar quando você estiver de novo na 0.52.

### Atualizar para a 0.50 {#upgrading-to-050}

A 0.50 adiciona [backups](/docs/devices/backups/), locais de armazenamento só de adição e locais sem chave. O
`rportd migrate` adiciona as colunas `add_only` e `keyless` a `storage_locations`, as tabelas `storage_backups`,
`storage_backup_runs`, `storage_backup_sets`, `storage_backup_objects`, `storage_backup_alerts` e
`storage_backup_reports`, e uma nova versão de `device_storage_report`. Nada de novo para a função de dispositivos.

Um nó da 0.49 ao lado de um da 0.50 não lê nenhuma das tabelas novas. Ele não conhece os locais só de adição, então os
tokens que ele cria para eles permitem que os dispositivos alterem e excluam arquivos, e ele não cria tokens para locais
sem chave. Atualize todos os nós antes de ativar **Os dispositivos só podem adicionar arquivos** ou de adicionar backups.

### Voltar da 0.50 para a 0.49 {#going-back-from-050-to-049}

A 0.49 inicia no banco de dados da 0.50 sem SQL: volte um nó após o outro para a versão antiga. Os backups param, e os
locais só de adição se comportam como locais comuns, como descrito acima. Os backups copiados até então ficam no bucket.

### Atualizar para a 0.49 {#upgrading-to-049}

A 0.49 adiciona [cópias e unidades na nuvem em perfis de dispositivos](/docs/devices/device-profiles/#cloud-storage). O
`rportd migrate` adiciona a coluna `storage` a `device_profiles`, e `profile_id`, `profile_item_id` e `profile_folder` a
`storage_copies` e `storage_drives`. Nada de novo para a função de dispositivos.

Até todos os nós estarem na 0.49, um nó da 0.48 ainda permite alterar ou excluir no dispositivo as cópias e unidades na nuvem de
um perfil; um nó da 0.49 depois as configura de novo como o perfil diz.

### Voltar da 0.49 para a 0.48 {#going-back-from-049-to-048}

A 0.48 inicia no banco de dados da 0.49 sem SQL: volte um nó após o outro para a versão antiga. As cópias e unidades na nuvem que
os perfis criaram ficam e funcionam, mas não acompanham mais o perfil delas até você voltar à 0.49.

### Atualizar para a 0.48 {#upgrading-to-048}

A 0.48 adiciona os [túneis em perfis de dispositivos](/docs/devices/device-profiles/#tunnels). O `rportd migrate` adiciona a
coluna `tunnels` a `device_profiles`, e `profile_id`, `profile_tunnel_id` e `profile_client_id` a `doors`. Nada de novo para a
função de dispositivos.

Nós da 0.47 ao lado de nós da 0.48 não causam problemas: eles repassam os túneis como qualquer outro, e não mexem nos túneis
de um perfil quando o alteram.

### Voltar da 0.48 para a 0.47 {#going-back-from-048-to-047}

A 0.47 inicia no banco de dados da 0.48 sem SQL: volte um nó após o outro para a versão antiga. Os túneis que os perfis
criaram ficam e funcionam, mas não acompanham mais o perfil deles até você voltar à 0.48.

### Atualizar para a 0.47 {#upgrading-to-047}

A 0.47 adiciona os [perfis de dispositivos](/docs/devices/device-profiles/). O `rportd migrate` adiciona as tabelas deles (`device_profiles`, `device_profile_groups`,
`device_profile_clients`, `device_settings`, `device_settings_status`).
Nada de novo para a função de dispositivos: só os processos da API usam essas tabelas. Dispositivos conectados a um
processo de dispositivos da 0.46 não recebem configurações do servidor até se reconectarem a um da 0.47.

### Voltar da 0.47 para a 0.46 {#going-back-from-047-to-046}

A 0.46 inicia no banco de dados da 0.47 sem SQL: volte um nó após o outro para a versão antiga. Os dispositivos que se
conectam à 0.46 funcionam com o que diz o arquivo de configuração deles. As tabelas ficam para quando você voltar à 0.47.

### Atualizar para a 0.45 {#upgrading-to-045}

A 0.45 adiciona o [armazenamento compartilhado](/docs/remote-access/shared-storage/), o [armazenamento do
Procy](/docs/self-hosting/fine-tuning-the-server/#procy-storage) e os [recursos ativados pelo
operador](/docs/self-hosting/multi-tenancy/#operator-enabled-features). O `rportd migrate` adiciona as tabelas deles
(`organization_features`, `feature_requests`, `shared_storage`, `shared_storage_rules`, `shared_storage_sessions`,
`procy_storage_orgs`, `procy_storage_logs`) e a função `rport_operator_feature_requests(text)` para o console do
operador, que ele concede às funções que já executam as leituras do operador. Nada de novo para a função de
dispositivos: só os processos da API usam essas tabelas.

A mesma migração ativa as gravações de áreas de trabalho para todas as organizações que gravam áreas de trabalho remotas
agora, para que continuem como antes; as outras organizações precisam que um operador as ative.

Nós da 0.44 ao lado da 0.45 não leem nenhuma das tabelas novas: eles não servem o armazenamento compartilhado e deixam
os administradores ativarem a gravação de áreas de trabalho sem os operadores. Atualize todos os nós antes de oferecer
o armazenamento compartilhado.

### Voltar da 0.45 para a 0.44 {#going-back-from-045-to-044}

A 0.44 inicia no banco de dados da 0.45 sem SQL: defina a versão antiga em um nó depois do outro. O armazenamento
compartilhado para: as unidades das pessoas não recebem mais acesso, e as cópias e unidades na nuvem nele param. Se
dispositivos copiaram para o armazenamento compartilhado, a 0.44 lista um local de armazenamento **Shared storage** (id
`shared`) sem bucket: deixe-o como está. Nada é excluído, nem no armazenamento do Procy, cujas exclusões esperam pela
0.45. As tabelas ficam para quando você voltar à 0.45.

### Atualizar para a 0.44 {#upgrading-to-044}

A 0.44 adiciona o [armazenamento em nuvem](/docs/remote-access/cloud-storage/). O `rportd migrate` adiciona as tabelas dele
(`storage_locations`, `storage_copies`, `storage_drives`, `storage_status`, `storage_pushes`) e duas funções para a função de
dispositivos, `device_storage_report(text, text, jsonb)` e `device_storage_request_push(text, text, text)`, que o mesmo comando
concede com `--grant-device-to`. Enquanto elas não forem concedidas, os processos de dispositivos iniciam, não guardam nenhum status
que os dispositivos informam e não pedem configurações aos processos de API: os dispositivos então só recebem as suas quando um
processo de API as envia (a cada alteração e a cada 30 minutos). As chaves de contas de serviço só viram tokens nos processos de
API, que têm o cofre.

Nós da 0.43 ao lado da 0.44 não causam problemas: eles não leem nenhuma das tabelas novas. Os dispositivos conectados a um processo
de dispositivos da 0.43 param as cópias e unidades na nuvem (nada é excluído) até se reconectarem a um da 0.44.

### Atualizar para a 0.38 {#upgrading-to-038}

A 0.38 pode [gravar áreas de trabalho remotas](/docs/remote-access/session-recording/#remote-desktops).
O `rportd migrate` adiciona as tabelas `desktop_recording_parts` e `desktop_stores` (o armazenamento que cada nó vê) e colunas
às tabelas de gravação; nenhuma função nova e nenhum direito novo para a função de dispositivos. As imagens das gravações ficam
fora do banco de dados, no [armazenamento](/docs/remote-access/session-recording/#where-desktop-recordings-are-kept) definido por
`[recordings] desktop_store`, que todos os nós precisam compartilhar. Atualize todos os nós antes que um administrador ative a gravação
de áreas de trabalho: o servidor se recusa a ativá-la enquanto um nó de uma versão anterior estiver rodando ou enquanto um nó vir
outro armazenamento.

Nós da 0.37 ao lado da 0.38 não prejudicam as gravações de áreas de trabalho: eles as listam como gravações sem saída, não reproduzem
nada delas, não contam nada delas nos limites dos terminais, e a retenção deles exclui as linhas delas (a 0.38 exclui
os arquivos que sobram um dia depois). Mas eles abrem áreas de trabalho sem gravação, inclusive onde as áreas de trabalho precisam ser gravadas: é
por isso que a configuração espera por todos os nós.

A 0.38 também adiciona aprovações de uma [área de trabalho remota gravada](/docs/remote-access/access-requests/#recorded-remote-desktop-only)
ou de ambos (sessões gravadas): a coluna `recorded_kind` das políticas dos grupos de clientes, com um gatilho que a limpa quando
`recorded_terminal_only` é desativado. Elas só podem ser escolhidas quando todos os nós rodam a 0.38. Um nó da 0.37 não deixa passar nada
para elas e lê um grupo de áreas de trabalho gravadas, ou de ambos, como um grupo só de terminais gravados; quando ele altera
um grupo desses, o tipo permanece, a menos que ele desative a configuração. Onde os grupos de um dispositivo não permitem nenhum terminal gravado
(só áreas de trabalho gravadas, ou nada em conjunto), a 0.38 encerra as aprovações de um terminal gravado e cancela as
solicitações delas, inclusive as que um nó da 0.37 faz, em até um minuto.

### Voltar da 0.44 para a 0.43 {#going-back-from-044-to-043}

A 0.43 inicia no banco de dados da 0.44 assim que a função de dispositivos não puder mais executar as funções de armazenamento em
nuvem da 0.44 (um processo de dispositivos da 0.43 se recusa a iniciar com uma função que não conhece):

```sql
-- Going back from 0.44 to 0.43: run as the owner of the schema
REVOKE EXECUTE ON FUNCTION device_storage_report(text, text, jsonb),
  device_storage_request_push(text, text, text) FROM procy_device;
```

Depois coloque a versão antiga em um nó depois do outro, como em uma atualização. Os dispositivos da 0.44 que se conectam a um nó
da 0.43 param todas as cópias para o armazenamento em nuvem e as unidades na nuvem, também as que usam o acesso do próprio
dispositivo ao Google. Nada é excluído: os arquivos já copiados ficam onde estão, e os dispositivos mantêm os índices das cópias e
os caches das unidades, com os arquivos que ainda não foram enviados. As tabelas de armazenamento ficam para quando você voltar à
0.44 (`rportd migrate --grant-device-to procy_device` concede as funções de novo); os dispositivos então recomeçam de onde
pararam.

### Voltar da 0.42 para a 0.41 {#going-back-from-042-to-041}

A 0.41 inicia e funciona no banco de dados da 0.42 sem nenhum SQL: coloque a versão antiga em um nó depois do outro, como em uma
atualização. Antes, remova `resume` da seção `[connect]` se você o definiu: a 0.41 não conhece a configuração e não
inicia com ela. As conexões voltam a terminar em uma interrupção, e os túneis abertos no site ou pela API se perdem quando um
processo de dispositivos reinicia.

### Voltar da 0.41 para a 0.40 {#going-back-from-041-to-040}

A 0.40 inicia e funciona no banco de dados da 0.41 sem nenhum SQL: coloque a versão antiga em um nó depois do outro, como em uma
atualização. Enquanto você roda a 0.40 de novo, todos os e-mails ficam em inglês, e o idioma da organização não pode ser visto nem alterado;
ele é guardado para quando você voltar à 0.41.

### Voltar da 0.40 para a 0.39 {#going-back-from-040-to-039}

A 0.40 mantém as tags e os rótulos dos dispositivos no servidor, e a migração dela faz o banco de dados mantê-los também. A 0.39 inicia e
funciona nesse banco de dados sem nenhum SQL: coloque a versão antiga em um nó depois do outro, como em uma atualização. O que muda
enquanto você roda a 0.39 de novo:

* As tags e os rótulos ficam como o Procy os tem. Os dispositivos não podem alterá-los, e editá-los no site ou pela API
  responde "ok", mas não altera nada. Planeje as mudanças de tags para depois de voltar à 0.40.
* A 0.39 não conhece a regra `label`: um grupo de clientes com uma regra dessas não corresponde a nenhum dispositivo, e salvar um grupo desses na 0.39 remove a
  regra. Anote esses grupos antes de voltar e defina as regras deles de novo na 0.40.
* Os novos endpoints (`/clients/{id}/access`, `/client-groups/preview`, adicionar um dispositivo a um grupo, membros
  e grupos de clientes dos grupos de usuários) respondem 404, e o site oculta o que precisa deles.

Avançar de novo também não exige nada. Nós misturados se comportam da mesma forma durante o minuto de uma atualização: uma alteração de tag
respondida por um nó da 0.39 se perde.

### Voltar da 0.38 para a 0.37 {#going-back-from-038-to-037}

1. Antes que o primeiro nó volte, desative a gravação de áreas de trabalho (**Desativado**) em todas as organizações que a têm ativada, ou avise os
   administradores delas: a 0.37 não grava áreas de trabalho e as abre sem gravação, diga a configuração o que disser.
2. Pare todos os nós da 0.38 e depois execute isto como o dono do schema (a função que executa `rportd migrate`), para todas as
   organizações de uma vez, antes que qualquer nó da 0.37 inicie. Com os nós parados, ninguém pede nem aprova nada
   entre o SQL e a 0.37. A 0.37 não conhece aprovações de uma área de trabalho gravada nem de sessões gravadas: o SQL encerra as
   que estão em andamento e cancela as que estão aguardando. Um grupo de clientes que permitia áreas de trabalho gravadas, ou ambos, passa a ser um que
   permite só terminais gravados, a configuração mais restrita que a 0.37 conhece. Para que nenhuma aprovação permita um terminal onde só uma
   área de trabalho era permitida, ele também encerra as aprovações em andamento do dispositivo e de um terminal gravado e cancela as
   solicitações delas que estão aguardando, nas organizações com um grupo só de áreas de trabalho gravadas. As pessoas pedem de novo. As tabelas impõem
   a segurança em nível de linha também ao dono delas, então a transação a suspende para as próprias instruções e a restaura:

   ```sql
   -- Going back from 0.38 to 0.37: run as the owner of the schema
   BEGIN;
   ALTER TABLE access_requests NO FORCE ROW LEVEL SECURITY;
   ALTER TABLE access_request_policies NO FORCE ROW LEVEL SECURITY;
   UPDATE access_requests SET ended_at = now(), ended_by = 'going back to 0.37', end_reason = 'revoked'
    WHERE kind IN ('recorded_desktop', 'recorded_session') AND state = 'approved' AND ended_at IS NULL
      AND ends_at > now();
   UPDATE access_requests SET state = 'cancelled', ended_at = now(), ended_by = 'going back to 0.37'
    WHERE kind IN ('recorded_desktop', 'recorded_session') AND state = 'pending';
   UPDATE access_requests SET ended_at = now(), ended_by = 'going back to 0.37', end_reason = 'revoked'
    WHERE kind IN ('device', 'recorded_terminal') AND state = 'approved' AND ended_at IS NULL AND ends_at > now()
      AND tenant_id IN (SELECT tenant_id FROM access_request_policies
                         WHERE recorded_terminal_only AND recorded_kind = 'recorded_desktop');
   UPDATE access_requests SET state = 'cancelled', ended_at = now(), ended_by = 'going back to 0.37'
    WHERE kind IN ('device', 'recorded_terminal') AND state = 'pending'
      AND tenant_id IN (SELECT tenant_id FROM access_request_policies
                         WHERE recorded_terminal_only AND recorded_kind = 'recorded_desktop');
   UPDATE access_request_policies SET recorded_kind = '' WHERE recorded_kind <> '';
   ALTER TABLE access_requests FORCE ROW LEVEL SECURITY;
   ALTER TABLE access_request_policies FORCE ROW LEVEL SECURITY;
   COMMIT;
   ```

   Não escolha áreas de trabalho gravadas para um grupo de clientes de novo antes de avançar outra vez.

3. Instale a 0.37 em cada nó e inicie-os. Nunca inicie um nó da 0.37 em um banco de dados da 0.38 antes que o SQL acima tenha
   sido executado: a 0.37 lê um grupo só de áreas de trabalho gravadas como um grupo só de terminais gravados e deixaria terminais
   passarem ali. Nada mais no Postgres precisa mudar: a 0.37 ignora as novas colunas e tabelas, mantém
   a configuração das áreas de trabalho como está quando um administrador altera a dos terminais e mostra as gravações de áreas de trabalho como
   gravações sem saída. A retenção dela exclui as linhas delas quando chega a hora.
4. As imagens ficam no armazenamento. A 0.37 não as lê nem as exclui. Para excluí-las, exclua `desktop/` no armazenamento
   (o diretório ou o bucket); para guardá-las para quando avançar de novo, deixe-as. De volta à 0.38, os arquivos sem
   linha são excluídos um dia depois, e os outros são reproduzidos como antes.

### Atualizar para a 0.36 {#upgrading-to-036}

A 0.36 adiciona [failover para túneis entre dispositivos](/docs/remote-access/tunnels-between-devices/#failover-several-entry-or-exit-devices),
[aprovações só de um terminal gravado](/docs/remote-access/access-requests/#recorded-terminal-only) e
[acesso de agentes](/docs/automation/agent-access/). O `rportd migrate` adiciona as tabelas deles, a coluna `kind` das solicitações de acesso
e a configuração `recorded_terminal_only` dos grupos de clientes. Um processo de dispositivos recebe duas funções novas,
`device_door_members` e `device_member_entry_doors`, concedidas com `--grant-device-to`. Elas são opcionais: sem elas,
um processo de dispositivos serve cada túnel só pelo primeiro dispositivo de entrada e de saída dele e avisa isso uma vez no log. A ordem:

1. Execute `rportd migrate --grant-device-to ROLE` com a nova versão.
2. Atualize todos os nós, primeiro o nó de bootstrap. Não reinicie um nó da versão mais antiga no meio do processo: depois que as
   funções são concedidas, o processo de dispositivos dele se recusa a iniciar até ser atualizado.
3. Só então dê a um túnel um segundo dispositivo de entrada ou de saída, exija terminais gravados para um grupo de clientes ou ative o acesso
   de agentes. Um nó da 0.35 só serve o primeiro dispositivo de entrada e de saída de um túnel, não conhece a configuração de um grupo
   de clientes (ele deixa passar ali uma aprovação do dispositivo) e não tem acesso de agentes.

Quando um operador da plataforma altera os agentes de uma organização, os tokens deles ou as ferramentas publicadas para eles, os
administradores dela são avisados por e-mail, como para o token de API de uma conta de serviço.

### Voltar da 0.36 para a 0.35 {#going-back-from-036-to-035}

Faça estes passos nesta ordem:

1. Antes que o primeiro nó volte, execute isto como o dono do schema (a função que executa `rportd migrate`), para todas as
   organizações de uma vez. A 0.35 deixa passar uma aprovação do dispositivo em todos os dispositivos e não tem agentes de IA, então isto encerra
   as aprovações do dispositivo em andamento nas organizações em que um grupo de clientes exige só terminais gravados (essas
   aprovações contavam como terminal gravado), desativa essa configuração, encerra as aprovações dos agentes, cancela as solicitações deles
   e desativa o acesso de agentes. As aprovações de um terminal gravado são mantidas e não deixam passar nada na 0.35. Os agentes,
   os tokens e as ferramentas deles ficam guardados para quando você avançar de novo. As tabelas impõem a segurança em nível de linha também ao dono delas, então
   a transação a suspende para as próprias instruções e a restaura:

   ```sql
   -- Going back from 0.36 to 0.35: run as the owner of the schema
   BEGIN;
   ALTER TABLE access_requests NO FORCE ROW LEVEL SECURITY;
   ALTER TABLE access_request_policies NO FORCE ROW LEVEL SECURITY;
   ALTER TABLE agent_requests NO FORCE ROW LEVEL SECURITY;
   ALTER TABLE agent_settings NO FORCE ROW LEVEL SECURITY;
   UPDATE access_requests SET ended_at = now(), ended_by = 'going back to 0.35', end_reason = 'revoked'
    WHERE kind = 'device' AND state = 'approved' AND ended_at IS NULL AND ends_at > now()
      AND tenant_id IN (SELECT tenant_id FROM access_request_policies WHERE recorded_terminal_only);
   UPDATE access_request_policies SET recorded_terminal_only = false WHERE recorded_terminal_only;
   UPDATE access_requests r SET ended_at = now(), ended_by = 'going back to 0.35', end_reason = 'revoked'
    WHERE r.state = 'approved' AND r.ended_at IS NULL AND r.ends_at > now()
      AND (r.requested_by LIKE 'agent:%/%'
           OR EXISTS (SELECT 1 FROM agent_requests a WHERE a.tenant_id = r.tenant_id AND a.request_id = r.id));
   UPDATE access_requests r SET state = 'cancelled'
    WHERE r.state = 'pending'
      AND (r.requested_by LIKE 'agent:%/%'
           OR EXISTS (SELECT 1 FROM agent_requests a WHERE a.tenant_id = r.tenant_id AND a.request_id = r.id));
   UPDATE agent_settings SET enabled = false, updated_at = now(), updated_by = 'going back to 0.35' WHERE enabled;
   ALTER TABLE access_requests FORCE ROW LEVEL SECURITY;
   ALTER TABLE access_request_policies FORCE ROW LEVEL SECURITY;
   ALTER TABLE agent_requests FORCE ROW LEVEL SECURITY;
   ALTER TABLE agent_settings FORCE ROW LEVEL SECURITY;
   COMMIT;
   ```

   Não ative de novo o acesso de agentes nem a configuração antes que os nós rodem a 0.35.

2. Retire os direitos da função de dispositivos sobre as funções que vieram com o failover, como dono das funções ou como
   superusuário, antes que o primeiro nó volte. Um processo de dispositivos da 0.35 se recusa a iniciar enquanto a função dele puder executá-las. Coloque
   o nome da sua função de dispositivos no lugar de `procy_device`:

   ```sql
   REVOKE EXECUTE ON FUNCTION device_door_members(text, text[]), device_member_entry_doors(text, text) FROM procy_device;
   ```

   A partir daí, os processos de dispositivos da 0.36 que ainda rodam só servem o primeiro dispositivo de entrada de cada túnel entre
   dispositivos, então siga para o próximo passo imediatamente.

3. Instale a 0.35 em cada nó, um logo depois do outro.

Os túneis mantêm o primeiro dispositivo de entrada e de saída; os outros ficam guardados em `door_members` e são ignorados. Em cada nó, ainda com
a 0.36 instalada, reverta também os arquivos SQLite do diretório de dados dele (isso não altera nada no Postgres):

```shell
rportd migrate -c /etc/rport/rportd.conf --back-to 0.35
```

Onde um nó roda processos de API e de dispositivos separados, use o arquivo de configuração do processo de dispositivos: o diretório de dados
dele tem os arquivos.

Para avançar, execute `rportd migrate` com `--grant-device-to` de novo antes de iniciar a 0.36 e reative o que você
desativou.

No SQLite, veja [voltar da 0.36 para a 0.35](/docs/self-hosting/quick-start/#going-back-from-036-to-035).

### Voltar da 0.35 para a 0.34 {#going-back-from-035-to-034}

Faça estes passos nesta ordem:

1. Desative as solicitações de acesso em todos os grupos de clientes: exclua todas as políticas de solicitação de acesso, na interface web ou com
   `DELETE /api/v1/access-requests/policies/{group_id}`. A 0.34 não verifica aprovações, e as políticas não são guardadas
   para quando você avançar de novo.
2. Se o `[oidc]` listar vários provedores, coloque de volta primeiro a configuração de provedor único, como descrito em
   [reverter um cluster](/docs/self-hosting/oidc/#upgrading-and-rolling-back-a-cluster).
3. Retire os direitos da função de dispositivos sobre as funções que vieram com as solicitações de acesso, como dono das funções
   ou como superusuário, antes que o primeiro nó volte. Coloque o nome da sua função de dispositivos no lugar de `procy_device`:

   ```sql
   REVOKE EXECUTE ON FUNCTION device_access_policies(text) FROM procy_device;
   REVOKE EXECUTE ON FUNCTION device_access_gating(text, text, text[]) FROM procy_device;
   ```

4. Instale a 0.34 em cada nó, um logo depois do outro.

Um processo de dispositivos da 0.35.0 deixa os arquivos SQLite do diretório de dados dele de um jeito que a 0.34 consegue abrir. Um da 0.35.0-rc.1
migrou o `api_sessions.db`, e a 0.34 então para na inicialização com `failed to open …/api_sessions.db: failed to migrate DB
to the latest version: file does not exist`. Nesses nós, antes de a 0.34 iniciar, execute, ainda com a 0.35 instalada:

```shell
rportd migrate -c /etc/rport/rportd.conf --back-to 0.34
```

Isso altera só os arquivos SQLite do diretório de dados, não o Postgres. Um processo de dispositivos não guarda sessões nesse
arquivo, então excluir o `api_sessions.db` e os arquivos `-wal` e `-shm` dele também funciona.

Para avançar de novo, execute `rportd migrate` com `--grant-device-to` antes de iniciar a 0.35 e atualize os nós um logo
depois do outro: a partir do momento em que ele é executado, um processo de dispositivos da 0.34 que reinicie se recusa a iniciar até que o nó dele
rode a 0.35. Defina de novo as políticas de solicitação de acesso.

No SQLite, veja [voltar da 0.35 para a 0.34](/docs/self-hosting/quick-start/#going-back-from-035-to-034).

### Voltar da 0.34 para a 0.33 {#going-back-from-034-to-033}

A 0.33 tem os túneis entre dispositivos desativados, a menos que o `rportd.conf` diga o contrário. Se você os usa, defina `enabled = true` em `[doors]`
em todos os nós primeiro. O mesmo vale para o `rport.conf` de um dispositivo cujo cliente volta para a 0.33. Os túneis que você criou são
mantidos de qualquer forma.

### Voltar da 0.33 ou posterior para a 0.32 {#going-back-from-033-or-later-to-032}

Se o `rportd.conf` tiver `enabled = true` em `[doors]`, remova isso de todos os nós primeiro: no Postgres, a 0.32 não inicia com essa configuração. Se
você nunca a definiu, não há nada a alterar: na 0.32, os túneis entre dispositivos ficam desativados.

Um processo de dispositivos da 0.32 se recusa a iniciar enquanto a função de banco de dados dele puder executar funções que ele não conhece, com uma mensagem que
as cita. Antes que o primeiro nó volte, retire esses direitos, como dono das funções ou como superusuário. Coloque
o nome da sua função de dispositivos no lugar de `procy_device`:

```sql
REVOKE EXECUTE ON FUNCTION device_entry_doors(text, text), device_door(text, text), device_client_node(text, text)
  FROM procy_device;
```

Vindo da 0.36 ou posterior, retire também os direitos de [voltar para a 0.35](#going-back-from-036-to-035).

Para avançar, execute `rportd migrate` com `--grant-device-to` de novo antes de iniciar a 0.33.

### Voltar da 0.32 para a 0.31 {#going-back-from-032-to-031}

Um processo de dispositivos da 0.31 se recusa a iniciar enquanto a função de banco de dados dele puder executar funções que ele não conhece, com uma mensagem que
as cita. Antes que o primeiro nó volte, retire esses direitos, como dono das funções ou como superusuário. Coloque
o nome da sua função de dispositivos no lugar de `procy_device`:

```sql
REVOKE EXECUTE ON FUNCTION device_public_ports(text), ingest_port_openers(jsonb) FROM procy_device;
```

A 0.31 não conhece a configuração de [portas públicas](/docs/self-hosting/fine-tuning-the-server/#public-ports): as portas de uma
organização configurada como Desativadas ou Com uma lista de IPs podem voltar a abrir para todos. Para avançar, execute `rportd migrate` com
`--grant-device-to` de novo antes de iniciar a 0.32.

No SQLite, a 0.31 não inicia em um banco de dados que a 0.32 alterou. Restaure o diretório de dados de um backup feito antes
da atualização.

## O cofre {#the-vault}

```toml
[vault]
  ## "kms" ou "local" (obrigatório no Postgres)
  key_provider = "local"
  local_key_file = "/etc/rport/vault.key"
  ## para "kms":
  #kms_key = "projects/<project>/locations/<location>/keyRings/<ring>/cryptoKeys/<key>"
```

Cada tenant recebe a própria chave aleatória do cofre, armazenada no Postgres e envolvida (wrapped) por uma chave de 32 bytes de um arquivo local
(`local`: hex ou base64; crie uma com `openssl rand -hex 32`) ou por uma chave do Google Cloud KMS (`kms`, usando as application
default credentials do Google, que precisam de direitos de criptografar e descriptografar com a chave). O cofre não precisa de frase secreta e
não pode ser bloqueado.

{{< hint type=important >}}
**Faça backup da chave de envolvimento.** Perder o arquivo de chave ou a chave do KMS faz perder o cofre de todos os tenants.
{{< /hint >}}

## Mover um servidor autônomo para o Postgres {#move-a-standalone-server-to-postgres}

O `rportd import` copia os dados de um servidor autônomo **parado** para um tenant. Ele só lê a origem e recusa
um diretório de dados que um servidor em execução ainda mantém. Importe antes de iniciar os servidores Postgres (ou enquanto estão parados):
logins e gravações no cofre durante uma importação podem colidir com os ids importados.

```shell
rportd import -c /etc/rport/rportd.conf \
  --from /var/lib/rport --from-config /etc/rport/rportd.conf.sqlite \
  --dsn 'postgres://rport_owner:…@db.example.com:5432/rport' \
  --with-history --dry-run
```

* `-c` é a configuração do servidor Postgres; `--from`, o diretório de dados antigo; `--from-config`, o arquivo de
  configuração antigo. Os usuários e as credenciais de cliente são lidos das configurações de autenticação antigas (arquivos de autenticação, `auth` ou
  tabelas `[database]` no SQLite).
* `--tenant` (padrão `default`) é o tenant de destino da importação. Com `--dsn` (o dono do schema), ele é criado se
  não existir.
* `--with-history` também copia tarefas, o log de auditoria, dados de monitoramento e notificações.
* `--dry-run` lê e verifica tudo e imprime as contagens, mas não grava nada.
* Os valores do cofre são descriptografados com a frase secreta antiga e criptografados com a nova chave do tenant. Passe a frase secreta em
  `RPORT_VAULT_PASSPHRASE` ou com `--vault-passphrase-stdin`, na primeira linha da entrada padrão.

A importação roda em uma única transação e imprime, para cada tipo de dado, quantas linhas leu, adicionou, encontrou já presentes e
ignorou, com os motivos. Executá-la de novo não adiciona nada novo. Os ids de cliente, as credenciais, as senhas, os tokens de API e os ids de tarefa
são mantidos, então clientes e usuários continuam sem alterações. Os usuários também mantêm as próprias chaves SSH, a menos que o tenant já tenha
outro usuário com aquele nome.

Os itens integrados da biblioteca (como `client-update` e `os-updates`) existem uma vez por tenant. A importação não copia um
item integrado que o tenant já tem; ela aponta os agendamentos e as tarefas que o usam para o item do tenant e lista os ids
que mapeou. Os seus próprios itens da biblioteca mantêm os ids.

## Executar vários nós {#run-several-nodes}

Vários nós podem compartilhar um banco de dados e atender os mesmos usuários, organizações, dispositivos e dados, atrás de um balanceador
de carga. Os nós não replicam dados entre si: o banco de dados é o único estado compartilhado, e todos os nós são o mesmo
binário.

### O que os nós compartilham {#what-the-nodes-share}

Dê a todos os nós:

* o mesmo `[api] jwt_secret`, para que um token emitido por um nó seja aceito pelos outros;
* o mesmo `[server] key_seed`, para que os dispositivos vejam a mesma impressão digital qualquer que seja o nó que alcancem;
* a mesma chave de envolvimento do cofre (a mesma `kms_key` ou o mesmo arquivo de chave);
* o mesmo `[server] url`, os endereços públicos para dispositivos que o pareamento entrega;
* os mesmos `purge_disconnected_clients` e `keep_disconnected_clients` (os limites de dispositivos são contados com eles);
* o mesmo fuso horário (`TZ`): os agendamentos disparam no horário cron do fuso do nó;
* o mesmo armazenamento de gravações de áreas de trabalho (servidor 0.38.0 e posteriores): o mesmo `[recordings]
  desktop_bucket`, ou um `desktop_directory` que seja um único diretório compartilhado por todos os nós (veja
  [onde as gravações de áreas de trabalho ficam guardadas](/docs/remote-access/session-recording/#where-desktop-recordings-are-kept));
* o **próprio** `[cluster] node_id`. Dois nós com o mesmo id reivindicariam os mesmos clientes.

### Funções dos nós {#node-roles}

`[storage] role` define o que um processo serve:

| Função | Serve | Login no banco de dados |
| --- | --- | --- |
| `all` (padrão) | a API, a interface e o listener de clientes | a função de aplicação |
| `api` | a API e a interface; sem listener de clientes | a função de aplicação |
| `device` | só o listener de clientes (`[api] address` precisa estar vazio) | a função de dispositivos |

Um **processo de dispositivos** se conecta com a função de dispositivos, restrita: ela só pode chamar as funções de que os dispositivos precisam (verificação de
credenciais, registros de clientes, regras de túneis, as funções de ingestão), nunca ler usuários, tokens, sessões ou o cofre. O que
os dispositivos informam vai para uma caixa de saída local (`outbox.db` no diretório de dados dele) e é enviado ao banco de dados em lotes,
então nada se perde enquanto o banco de dados fica inacessível por pouco tempo. Um processo de dispositivos não precisa de `jwt_secret` nem de `[vault]`.
Uma invasão pelo listener de clientes cai em um processo que não consegue ler contas.

Clusters pequenos podem rodar um processo `all` por nó. Para o isolamento mais forte, rode dois processos do mesmo binário
em cada nó, com usuários de sistema diferentes e logins de banco de dados diferentes: um processo `api` e um processo `device`,
ambos com o mesmo `node_id`.

### Chamadas entre nós {#peer-calls}

Sem chamadas entre nós, só **um** nó pode aceitar conexões de clientes. Rode-o com `role = "all"` e todos os outros nós
com `role = "api"`. O nó `all` mantém um lease no banco de dados; um segundo nó `all` se recusa a iniciar ("node …
accepts the client connections of this database") até que o primeiro esteja parado há um minuto. Os nós de API respondem
"client is not connected" para trabalhos em clientes (comandos, scripts, túneis), então envie esse trabalho ao nó `all`.

Com chamadas entre nós, qualquer número de nós aceita clientes, e todo processo de API pode trabalhar em qualquer cliente: ele procura no banco de dados o
nó que mantém a conexão do cliente e repassa o trabalho (comandos e scripts com saída ao vivo,
envios, túneis, verificações de porta, status de atualização, tags e rótulos). Os nós chamam uns aos outros por HTTPS com TLS mútuo:

```toml
[cluster]
  node_id = "node-1"
  region = "us-central1"            # informativo
  ## Onde os outros nós alcançam este processo (só processos com listener de clientes).
  peer_address = "10.20.0.5:7443"
  #peer_listen = "0.0.0.0:7443"     # o endereço de bind, se não for peer_address
  trust_domain = "rport"            # padrão
  ca_file = "/etc/rport/peer/ca.crt"
  cert_file = "/etc/rport/peer/node.crt"
  key_file = "/etc/rport/peer/node.key"
```

As chamadas entre nós ficam ativadas quando os arquivos de certificado estão definidos. Todos os certificados vêm de uma única CA e levam o id do nó e as
funções do processo como URIs `spiffe://<trust_domain>/role/<role>/node/<node_id>`: a função `api` para um processo que faz
chamadas, `device` para um que as responde, as duas para um processo `all`. Um processo só responde a quem chama com a função `api`,
então um processo de dispositivos não consegue fazer outros nós executarem comandos, e quem chama verifica se o certificado que responde é
o `device` do nó que o banco de dados indica. Os arquivos de certificado são relidos quando mudam, então certificados de curta duração
podem ser trocados sem reinicialização.

A emissão dos certificados fica a cargo da sua implantação. Para desenvolvimento e testes, `rportd cluster ca` e
`rportd cluster cert` criam uma CA e certificados de nó. Também só para desenvolvimento, `peer_secret_file` (um segredo
compartilhado de pelo menos 16 caracteres) com `insecure_dev = true` substitui os certificados: HTTP simples, e qualquer pessoa com
o segredo pode se passar por qualquer função. Mantenha a porta entre nós acessível só a partir dos próprios nós do cluster.

### Um processo de API e um processo de dispositivos {#an-api-process-and-a-device-process}

As duas metades de um nó, compartilhando `node_id`, `key_seed` e a CA. O processo de API:

```toml
[server]
  url = ["https://connect.example.com"]
  key_seed = "…"
  data_dir = "/var/lib/rport-api"

[api]
  address = "0.0.0.0:3000"
  base_url = "https://procy.example.com"
  jwt_secret = "…"
  doc_root = "/opt/procy/docroot"
  trusted_proxies = ["10.0.0.0/8"]

[storage]
  backend = "postgres"
  dsn_file = "/etc/rport/api-dsn"
  role = "api"

[vault]
  key_provider = "kms"
  kms_key = "projects/…/cryptoKeys/…"

[cluster]
  node_id = "node-1"
  ca_file = "/etc/rport/peer/ca.crt"
  cert_file = "/etc/rport/peer/api.crt"
  key_file = "/etc/rport/peer/api.key"
```

O processo de dispositivos:

```toml
[server]
  address = "0.0.0.0:8080"
  url = ["https://connect.example.com"]
  key_seed = "…"
  data_dir = "/var/lib/rport-device"
  ## o nome público próprio deste nó: os túneis abertos aqui são alcançados por ele
  tunnel_host = "node-1.connect.example.com"
  used_ports = ['20000-30000']

[api]
  address = ""

[storage]
  backend = "postgres"
  dsn_file = "/etc/rport/device-dsn"
  role = "device"

[cluster]
  node_id = "node-1"
  peer_address = "10.20.0.5:7443"
  peer_listen = "0.0.0.0:7443"
  ca_file = "/etc/rport/peer/ca.crt"
  cert_file = "/etc/rport/peer/device.crt"
  key_file = "/etc/rport/peer/device.key"
```

Se você ativar a [medição ou o faturamento](/docs/self-hosting/payment-provider/), defina `[metering]` e `[billing]` nos dois
processos: os processos de dispositivos também contam os bytes dos túneis e impõem os limites de transferência.

### Balanceador de carga {#load-balancer}

Use dois nomes de host, por exemplo `procy.example.com` para a interface e a API e `connect.example.com` para os dispositivos.

* **A interface e a API** vão para os processos de API (ou `all`). Mantenha-os perto do banco de dados: uma requisição à API faz muitas
  consultas em sequência, então um processo de API a uma região de distância fica muito mais lento.
* **Os dispositivos** vão para os processos de dispositivos (ou `all`) de todas as regiões. As conexões dos dispositivos são websockets de longa duração:
  defina o timeout do backend bem acima do keepalive do cliente e drene as conexões devagar quando um nó sair.
  Os dispositivos se reconectam sozinhos a outro nó.
* **O TLS** termina no balanceador de carga; liste os endereços dele em `trusted_proxies` dos processos de API. Atrás de um balanceador
  de carga, todos os dispositivos parecem vir dos endereços dele, então defina `max_failed_login = 0` em `[server]` dos processos
  de dispositivos, ou a senha errada de um dispositivo bane todo mundo (veja
  [proteger o servidor](/docs/self-hosting/securing-the-server/)).
* **Os túneis** contornam o balanceador de carga: um túnel de porta é alcançado no `tunnel_host` do nó que o mantém, mais a
  porta dele, então dê a cada nó de dispositivos um nome público próprio e abra os `used_ports` dele no firewall. As portas são alocadas
  por nó. Os [túneis em subdomínios](/docs/remote-access/tunnels-on-subdomains/) ainda não são configurados por nó.

Alguns estados ficam no processo de API que os criou. Se vários processos de API servem a interface, o balanceador de carga precisa
mandar as requisições de um usuário sempre para o mesmo (afinidade de sessão) para:

* o login com dois fatores: o código enviado no login só é conhecido pelo processo que o enviou;
* tentativas de login e banimentos: cada processo conta os logins malsucedidos por conta própria;
* os códigos de pareamento de dispositivos;
* a saída ao vivo de tarefas na interface (websockets) e os envios em andamento.

### Como os nós ficam sincronizados {#how-the-nodes-stay-in-sync}

* **Caches.** Cada nó guarda em cache os clientes e as sessões da API. Uma alteração em um nó chega aos outros em cerca de um segundo
  por um feed de alterações no banco de dados (`NOTIFY` mais polling). Uma sessão revogada em um nó (logout, troca de
  senha, usuário excluído) é recusada pelos outros. Um nó que não consegue ler um cliente ou um agendamento alterado tenta de novo a cada
  poucos segundos até conseguir.
* **Trabalho em segundo plano.** Limpezas, poda da biblioteca, consolidações de medição e tarefas de faturamento rodam em um nó por vez: um nó
  pega um lease no banco de dados e o renova; quando ele para, outro assume em cerca de um intervalo e meio.
* **Agendamentos.** Todos os nós conhecem todos os agendamentos. Cada execução é registrada no banco de dados antes de começar, então ela começa
  uma única vez, por mais nós que estejam prontos para iniciá-la. Sem chamadas entre nós, só o nó `all` inicia execuções.
* **Dispositivos conectados.** Os processos de dispositivos registram cada conexão no banco de dados e a renovam a cada 20 segundos. Um
  dispositivo que se conecta a um segundo nó substitui a sessão mais antiga dele. Quando um nó morre sem avisar, os dispositivos dele passam a
  aparecer desconectados em cerca de um minuto.
* **Reiniciar um nó.** Os dispositivos dele se conectam de novo depois de cerca de 5 a 16 segundos, talvez a outro nó. O trabalho para um
  dispositivo que perdeu a conexão há menos de cerca de 30 segundos (comandos, scripts, túneis, envios, terminais) espera
  até cerca de 20 segundos por ele e falha com "client is not connected" se o dispositivo demorar mais. Um comando que pode
  ter chegado ao dispositivo nunca é enviado duas vezes: se a conexão entre os nós cair antes da resposta, o erro
  diz que não se sabe se o comando foi executado.
* **Túneis depois de uma reinicialização.** Os túneis de um dispositivo voltam quando ele se reconecta, ao nó reiniciado ou a
  outro: o nó os lê do banco de dados, e um processo de dispositivos também da caixa de saída dele, para que um túnel
  fechado logo antes da reinicialização continue fechado. Cada um é verificado de novo como se fosse aberto agora (veja
  [quando o dispositivo se reconecta](/docs/remote-access/managing-tunnels/#when-the-device-reconnects)). Os nós da 0.41 e
  anteriores não fazem isso; um cluster com os dois traz os túneis de volta só nos nós mais novos. Isso não precisa de migração nem de
  direito novo para a função de dispositivos. Um processo de dispositivos envia a caixa de saída dele antes de parar e responde ao fechamento de um túnel
  assim que o banco de dados o registra. O arquivo da caixa de saída ganha um índice de estados de clientes na primeira inicialização; a 0.41 ainda consegue usar o
  arquivo. Enquanto o cluster tiver nós das duas versões, não mova dispositivos entre organizações: um túnel gravado pela
  0.41 não registra a organização dele, então um nó mais novo pode iniciá-lo de novo na nova organização do dispositivo.

### Operar um cluster {#operating-a-cluster}

* **Transações longas seguram todos os nós.** Uma transação deixada aberta no banco de dados (uma sessão `psql` ociosa que
  alterou algo, uma importação longa) atrasa o feed de alterações até terminar; os nós registram um aviso. Defina
  `idle_in_transaction_session_timeout` no banco de dados e prefira um servidor de banco de dados que não rode também transações
  longas de outros aplicativos.
* **O feed de alterações guarda três dias.** Um nó parado por mais tempo (ou isolado do banco de dados) recarrega o que
  guarda em cache.
* **Depois de restaurar um dump em outro servidor Postgres**, execute `rportd migrate` antes de iniciar os nós: ele zera
  o feed de alterações, cujos ids de transação vêm do servidor antigo. Os nós se recusam a iniciar até lá.
* **Quando o banco de dados cai**, os dispositivos conectados mantêm as sessões e os túneis, e os processos de dispositivos enfileiram os resultados
  na caixa de saída deles. Novas conexões de dispositivos são recusadas e tentadas de novo, e a interface e a API retornam erros.
* **Qual nó serve o quê.** A página **Servers** do console do operador lista os nós com listener de clientes, o
  status, a versão, os dispositivos online e o tráfego deles ([Organizações](/docs/self-hosting/multi-tenancy/)).

## Organizações, cadastro e faturamento {#organizations-signup-and-billing}

Estes recursos precisam do Postgres e têm páginas próprias:

* [Organizações](/docs/self-hosting/multi-tenancy/): operadores da plataforma, organizações, membros de várias
  organizações, limites de dispositivos e cadastro por conta própria.
* [Uso, planos e pagamentos](/docs/self-hosting/payment-provider/): medição, planos de faturamento, limites de transferência e
  Stripe.
* [Entrar com Google ou Microsoft](/docs/self-hosting/oidc/): obrigatório para os operadores da plataforma.

## Desenvolvimento {#developing}

`go run ./server/storage/postgres/pgtest/devdb` inicia um Postgres descartável sem Docker e imprime uma seção `[storage]`
para ele. Execute os testes do Postgres com `make test-postgres`, ou com `RPORT_TEST_POSTGRES_URL` definido como uma URL de
superusuário; sem ela, eles são ignorados.
