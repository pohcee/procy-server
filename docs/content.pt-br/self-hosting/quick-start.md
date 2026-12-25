---
title: 'Início rápido: instalar o servidor Procy'
weight: 10
slug: quick-start
source_hash: 41385600a792bab695279d4bc236f052f08d0d17d9ee54b4dfc702a0c52d9b2a
---

{{< toc >}}

Instale o servidor Procy (`rportd`) na sua própria máquina e conecte um primeiro cliente (`rport`) manualmente. Esta página é para auto-hospedagem. Se você prefere não administrar um servidor, use o Procy hospedado: nós o operamos para você em [procy.sh](https://procy.sh), e você começa [criando uma conta](/docs/hosted/getting-started/).

Fazer isso uma vez manualmente mostra o que acontece nos bastidores. Mais tarde, você normalmente vai adicionar clientes com o [pareamento](/docs/devices/client-pairing/) pela interface web.

![Início rápido: instale o servidor, inicie-o e copie a impressão digital, conecte um cliente e então use SSH pelo túnel](/docs/images/procy-quick-start.svg)

## Obter os binários {#get-the-binaries}

Baixe os arquivos da [versão mais recente](https://github.com/pohcee/procy-server/releases/latest):

* o servidor: `rportd_<version>_linux_x86_64.tar.gz`;
* o cliente: arquivos `tar.gz` para Linux, macOS e FreeBSD em várias arquiteturas, um `zip` e um `msi` para Windows, e pacotes DEB e RPM.

Para compilar a partir do código-fonte, execute `make build`; os binários `rport` e `rportd` aparecem no diretório atual.

Os comandos abaixo consultam primeiro a versão mais recente:

```shell
VERSION=$(curl -fsSL https://api.github.com/repos/pohcee/procy-server/releases/latest \
  | sed -n 's/.*"tag_name": *"\([^"]*\)".*/\1/p')
```

## Experimentar sem instalar {#try-it-without-installing}

Para ver o Procy funcionando, execute o servidor a partir de qualquer conta sem privilégios:

```shell
curl -LO "https://github.com/pohcee/procy-server/releases/download/${VERSION}/rportd_${VERSION}_linux_x86_64.tar.gz"
tar vxzf rportd_${VERSION}_linux_x86_64.tar.gz rportd
KEY=$(openssl rand -hex 18)
CLIENT_PASSWORD=$(openssl rand -hex 12)
./rportd --log-level info --data-dir /var/tmp/ --key $KEY --auth client1:$CLIENT_PASSWORD
```

O `rportd` escuta os clientes na porta 8080 e grava a sua impressão digital em `/var/tmp/rportd-fingerprint.txt`. Os clientes usam a impressão digital para verificar se estão falando com o seu servidor.

Em outra máquina, conecte um cliente e mapeie a porta 2222 do servidor para a porta 22 do cliente:

```shell
./rport --auth client1:<CLIENT_PASSWORD> --fingerprint <FINGERPRINT> <SERVER_IP>:8080 2222:22
```

Agora `ssh -p 2222 <SERVER_IP>` chega ao cliente. Se você omitir a porta do servidor (`./rport ... 22`), o servidor escolhe uma livre. `./rportd --help` e `./rport --help` listam todas as opções.

## Instalar o servidor {#install-the-server}

Use uma máquina na internet pública, de preferência com um nome DNS. Abaixo, ela se chama `procy.example.com`.

{{< hint type=caution >}}
**Não execute o servidor como root.** Ele não precisa de direitos de root, e o `rportd` se recusa a iniciar como root, a menos que você defina `allow_root`. Use um usuário sem privilégios, normalmente `rport`.
{{< /hint >}}

```shell
curl -LO "https://github.com/pohcee/procy-server/releases/download/${VERSION}/rportd_${VERSION}_linux_x86_64.tar.gz"
sudo tar vxzf rportd_${VERSION}_linux_x86_64.tar.gz -C /usr/local/bin/ rportd
sudo useradd -d /var/lib/rport -m -U -r -s /bin/false rport
sudo mkdir /etc/rport/ /var/log/rport/
sudo chown rport /var/log/rport/
sudo tar vxzf rportd_${VERSION}_linux_x86_64.tar.gz -C /etc/rport/ rportd.example.conf
sudo cp /etc/rport/rportd.example.conf /etc/rport/rportd.conf
```

### Definir os seus próprios segredos {#set-your-own-secrets}

O `rportd` se recusa a iniciar com os marcadores e valores de exemplo do `rportd.example.conf` (`<YOUR_SEED>`, `<YOUR_SECRET>`, `admin:foobaz`, `clientAuth1:1234`). Abra `/etc/rport/rportd.conf` e defina:

* `key_seed` em `[server]`: uma string aleatória da qual o par de chaves do servidor é derivado. Os clientes passam a aceitar somente a impressão digital resultante, então guarde esse valor e nunca o altere.
* As credenciais dos clientes em `[server]`, por exemplo `auth = "client1:<a strong password>"`. Para uma credencial por cliente, veja [autenticação de clientes](/docs/self-hosting/client-authentication/).
* As credenciais da API em `[api]`, por exemplo `auth = "admin:<a strong password>"`. A configuração de exemplo ativa a API na porta 3000, e o `rportd` não a inicia sem autenticação. Para vários usuários, veja [autenticação da API](/docs/api-and-cli/api-authentication/).

Para definir o `key_seed` pela linha de comando:

```shell
KEY_SEED=$(openssl rand -hex 18)
sudo sed -i "s/key_seed = .*/key_seed = \"${KEY_SEED}\"/g" /etc/rport/rportd.conf
```

Deixe o `jwt_secret` vazio: o `rportd` gera um na primeira inicialização e o salva como `rportd-jwt-secret.txt` no diretório de dados, para que os logins sobrevivam aos reinícios.

### Verificar se ele inicia {#check-that-it-starts}

Inicie o servidor em primeiro plano com o usuário `rport`:

```shell
sudo -u rport rportd -c /etc/rport/rportd.conf --log-level info
```

Acompanhe o log com `tail -f /var/log/rport/rportd.log` e copie a impressão digital de `/var/lib/rport/rportd-fingerprint.txt`: os seus clientes precisam dela.

### Executar com o systemd {#run-it-with-systemd}

Pare o `rportd` e registre-o como serviço:

```shell
sudo rportd --service install --service-user rport --config /etc/rport/rportd.conf
sudo systemctl enable --now rportd
```

Isso cria `/etc/systemd/system/rportd.service`.

{{< hint type=note title="A conexão é criptografada?" >}}
Sempre. Os clientes falam com o servidor por SSH dentro de HTTP, usando o par de chaves ECDSA do servidor. A impressão digital garante que um cliente só se conecte ao seu servidor: sem ela, um intermediário (man in the middle) poderia se passar pelo seu servidor e assumir os seus túneis. Coloque um proxy reverso com TLS na frente para ter SSH sobre HTTPS.
{{< /hint >}}

## Conectar um cliente {#connect-a-client}

### Testar na linha de comando {#try-it-on-the-command-line}

No cliente, aqui `client1.example.com`, instale o binário:

```shell
curl -LO "https://github.com/pohcee/procy-server/releases/download/${VERSION}/rport_${VERSION}_linux_x86_64.tar.gz"
sudo tar vxzf rport_${VERSION}_linux_x86_64.tar.gz -C /usr/local/bin/ rport
```

Encaminhe a porta 2222 de `procy.example.com` para a porta 22 do cliente:

```shell
rport --auth client1:<CLIENT_PASSWORD> --fingerprint <FINGERPRINT> --data-dir=/tmp \
  procy.example.com:8080 2222:0.0.0.0:22
```

O log do servidor mostra o novo túnel. `ssh -p 2222 procy.example.com` agora leva você ao cliente, mesmo que ele esteja atrás de um firewall.

### Executar um cliente Linux com o systemd {#run-a-linux-client-with-systemd}

```shell
sudo tar vxzf rport_${VERSION}_linux_x86_64.tar.gz -C /usr/local/bin/ rport
sudo useradd -d /var/lib/rport -U -m -r -s /bin/false rport
sudo mkdir /etc/rport/ /var/log/rport/
sudo chown rport /var/log/rport/
sudo tar vxzf rport_${VERSION}_linux_x86_64.tar.gz -C /etc/rport/ rport.example.conf
sudo cp /etc/rport/rport.example.conf /etc/rport/rport.conf
sudo rport --service install --service-user rport --config /etc/rport/rport.conf
```

Edite `/etc/rport/rport.conf`. Uma configuração mínima:

```text
[client]
server = "procy.example.com:8080"
fingerprint = "<FINGERPRINT>"
auth = "client1:<CLIENT_PASSWORD>"
remotes = ['2222:22']
```

`remotes` configura um túnel permanente: a porta 22 do cliente vira a porta 2222 do servidor. Omita-o para se conectar sem túnel e abrir túneis [sob demanda](/docs/remote-access/on-demand-tunnels/).

```shell
sudo systemctl enable --now rport
```

### Executar um cliente Windows {#run-a-windows-client}

Baixe `rport_<version>_windows_x86_64.zip` da [versão mais recente](https://github.com/pohcee/procy-server/releases/latest) e extraia-o em `C:\Program Files\rport`. Renomeie `rport.example.conf` para `rport.conf` e edite-o:

```text
[client]
server = "procy.example.com:8080"
fingerprint = "<FINGERPRINT>"
auth = "client1:<CLIENT_PASSWORD>"
remotes = ['3300:3389']
```

Isso disponibiliza a porta 3389 (Área de Trabalho Remota) do cliente na porta 3300 do servidor. Teste a partir de um prompt de comando com direitos de administrador:

```shell
cd "C:\Program Files\rport"
rport.exe -c rport.conf
```

Se não houver erros, tente uma conexão de Área de Trabalho Remota com `procy.example.com:3300`. Depois, pare o cliente com CTRL-C, registre-o e inicie-o como serviço:

```shell
rport.exe --service install -c rport.conf
sc start rport
```

O serviço inicia junto com o sistema. Para mudar isso, execute `sc config rport start=disabled`.

### Outros sistemas {#other-systems}

[Instalar e executar um cliente](/docs/devices/install-and-run-a-client/) trata do macOS e dos outros instaladores.

## Arquivos de configuração {#configuration-files}

Os dois programas leem o arquivo de configuração indicado com `--config` (ou `-c`). Os exemplos comentados [`rportd.example.conf`](https://github.com/pohcee/procy-server/blob/main/rportd.example.conf) e [`rport.example.conf`](https://github.com/pohcee/procy-server/blob/main/rport.example.conf) estão nos pacotes de cada versão e listam todas as configurações. As opções de linha de comando e as variáveis de ambiente têm prioridade sobre o arquivo de configuração.

## Atualizações {#upgrades}

Pare o `rportd`, copie o diretório de dados (`/var/lib/rport`) para um lugar seguro, instale a nova versão e inicie-o de novo. Ele migra os seus bancos de dados na inicialização. No Postgres, siga [as atualizações do Postgres](/docs/self-hosting/postgres/#upgrades).

### Voltar da 0.38 para a 0.37 {#going-back-from-038-to-037}

A 0.37 não inicia com bancos de dados que a 0.38 migrou. Com a 0.38 ainda instalada, pare o servidor, copie o diretório de dados e leve os bancos de dados de volta para a 0.37:

```shell
sudo -u rport rportd migrate -c /etc/rport/rportd.conf --back-to 0.37
```

Depois, instale a 0.37 e inicie-a. As [gravações de áreas de trabalho](/docs/remote-access/session-recording/#remote-desktops) somem do `recordings.db`, assim como a configuração das áreas de trabalho; as gravações de terminais ficam. As imagens delas ficam em `desktop-recordings` no diretório de dados (ou no `desktop_directory` que você definiu): exclua esse diretório para excluí-las. A 0.37 abre áreas de trabalho remotas sem gravação.

As aprovações de uma [área de trabalho remota gravada](/docs/remote-access/access-requests/#recorded-remote-desktop-only), ou de ambos, terminam, e as solicitações delas são canceladas. Um client group que permitia áreas de trabalho gravadas, ou ambos, passa a permitir somente terminais gravados, a configuração mais restrita que a 0.37 conhece; em uma organização com um grupo somente de áreas de trabalho gravadas, as aprovações do dispositivo e de um terminal gravado também terminam, e as solicitações delas são canceladas, para que nenhuma permita um terminal onde só uma área de trabalho era permitida. As pessoas pedem de novo.

### Voltar da 0.36 para a 0.35 {#going-back-from-036-to-035}

A 0.35 não inicia com bancos de dados que a 0.36 migrou. Com a 0.36 ainda instalada, pare o servidor, copie o diretório de dados como abaixo e leve os bancos de dados de volta para a 0.35:

```shell
sudo -u rport rportd migrate -c /etc/rport/rportd.conf --back-to 0.35
```

Depois, instale a 0.35 e inicie-a. O que só a 0.36 tem some: os dispositivos de entrada e de saída adicionais dos [túneis entre dispositivos](/docs/remote-access/tunnels-between-devices/) (cada túnel mantém os primeiros), a configuração dos client groups que exigem [somente um terminal gravado](/docs/remote-access/access-requests/#recorded-terminal-only) e as aprovações desse tipo, e o [acesso de agentes](/docs/automation/agent-access/). Nenhuma aprovação deixa passar mais do que antes: em uma organização onde um client group exigia somente terminais gravados, as aprovações em vigor de um dispositivo terminam, assim como as aprovações dos agentes. As pessoas pedem de novo.

Para voltar ainda mais, para a 0.34, leve os bancos de dados de volta para a 0.34 no lugar, da mesma forma.

### Voltar da 0.35 para a 0.34 {#going-back-from-035-to-034}

A 0.34 não inicia com bancos de dados que a 0.35 migrou: ela para com `failed to open …: failed to migrate DB to the latest version: file does not exist`. Com a 0.35 ainda instalada, leve-os de volta primeiro:

1. Se `[oidc]` listar vários provedores, restaure a configuração de um único provedor, como descrito em [reverter](/docs/self-hosting/oidc/#upgrading-and-rolling-back-a-cluster).
2. Pare o servidor e copie o diretório de dados:

   ```shell
   sudo systemctl stop rportd
   sudo cp -a /var/lib/rport /var/lib/rport.0.35
   ```

3. Leve os bancos de dados de volta para a 0.34. O comando exibe uma linha por arquivo:

   ```shell
   sudo -u rport rportd migrate -c /etc/rport/rportd.conf --back-to 0.34
   ```

4. Instale a 0.34 e inicie-a.

Dispositivos, usuários e as sessões deles, client groups e túneis entre dispositivos ficam. O que só a 0.35 tem some: as [solicitações de acesso](/docs/remote-access/access-requests/) e as suas configurações, e os logins com os outros provedores. A 0.34 não grava terminais: o `recordings.db` e o `recording-modes.json` ficam no diretório de dados, sem uso, e uma organização que exige gravação recebe terminais sem ela.

Para avançar de novo, instale a 0.35 e inicie-a. Ela migra os bancos de dados de novo, e as gravações voltam. Configure as solicitações de acesso de novo.

## Próximos passos {#next-steps}

* Instale a [interface web](/docs/self-hosting/web-ui/) e [ative o HTTPS](/docs/self-hosting/securing-rportd-with-https/).
* Leia como [proteger o servidor](/docs/self-hosting/securing-the-server/).
* Deixe os clientes esperarem sem túnel e abra [túneis sob demanda](/docs/remote-access/on-demand-tunnels/).
* Para executar vários servidores, ou várias organizações em um só, passe para o [Postgres](/docs/self-hosting/postgres/).
