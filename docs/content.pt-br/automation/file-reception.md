---
title: "Enviar arquivos para dispositivos"
weight: 40
slug: file-reception
source_hash: f0d396d8264b48110e196f82c723ea1f35910e3c659eebc2ad81f051d3378071
---
{{< toc >}}

Copie um arquivo do seu computador para um ou vários dispositivos através do servidor Procy, por exemplo para distribuir software
ou arquivos de configuração. Isso funciona no Procy hospedado e em servidores auto-hospedados.

{{< mermaid class="text-center">}}
flowchart TD
    1[Seu navegador, procy-cli ou curl]-->|envio por HTTPS|2[Servidor Procy]
    2-->|SFTP pela conexão do dispositivo|3[Dispositivo]
    2-->|SFTP pela conexão do dispositivo|4[Dispositivo]
    2-->|SFTP pela conexão do dispositivo|5[Dispositivo]
{{< /mermaid >}}

Você envia o arquivo uma vez. O servidor o guarda em uma pasta temporária e avisa cada dispositivo pela
conexão que o dispositivo já mantém. Cada dispositivo o baixa com SFTP por essa conexão, confere o checksum MD5,
define o modo e o dono, se solicitado, e o move para o destino. Depois, o servidor exclui a cópia dele.

## Antes de começar {#before-you-start}

* O dispositivo precisa aceitar arquivos. Ao instalar um cliente pela interface web, marque **Ativar a transferência de arquivos**
  (opção `-r` do instalador). Para permitir que o dispositivo grave em qualquer lugar e altere donos de arquivos no Linux, marque também **Ativar permissão de sudo
  para a transferência de arquivos** (`-b`); veja [para onde os arquivos podem ir](#where-files-may-go).
* O seu grupo de usuários precisa da permissão **uploads** (veja [permissões](/docs/hosted/permissions-model/)).
* Por padrão, os arquivos são limitados a 10 MB (`[api] max_filepush_size` em servidores auto-hospedados). No Procy hospedado, os envios
  contam para a transferência da sua organização, e novos envios são recusados no
  [limite rígido de transferência](/docs/hosted/billing-and-usage/#when-you-reach-the-transfer-allowance).

## Enviar um arquivo pela interface web {#send-a-file-from-the-web-interface}

Abra a página do dispositivo, aba **Arquivos**, **Enviar um arquivo**:

1. **Arquivo local**: escolha o arquivo.
2. **Caminho remoto**: a pasta e o nome do arquivo no dispositivo, como `/tmp/test.txt` ou `C:\Windows\temp\test.txt`.
3. Opcionalmente:
   * **Forçar substituição**: substitui o arquivo se ele já existir. Sem isso, um arquivo existente fica como está.
   * **Sincronizar**: se o arquivo existir, substitui-o só quando o conteúdo for diferente e aplica o modo e o dono abaixo.
   * **Modo (opcional)**, **Usuário (opcional)**, **Grupo (opcional)** (só Unix): as permissões do arquivo, como
     `0644`, e o dono. Por padrão, o arquivo pertence ao usuário e ao grupo que executam o cliente Procy.
4. Envie.

## Enviar um arquivo pela API {#send-a-file-through-the-api}

`POST /files` recebe um formulário multipart (não JSON). O arquivo vai na parte `upload`; as outras partes definem os destinos
e as opções:

```shell
curl -s -u 'you@example.com:<api-token>' -X POST https://procy.sh/api/v1/files \
  -F 'upload=@./nginx.conf' \
  -F 'client_id=89C4AB76-D90A-555C-85BF-9F8770A3036F' \
  -F 'client_id=b4f795ef-718f-4f69-8f6f-b304b38a904f' \
  -F 'dest=/etc/nginx/nginx.conf' \
  -F 'sync=true' \
  -F 'mode=0644' \
  -F 'user=root' \
  -F 'group=root'
```

`upload` (obrigatório)
: O arquivo.

`dest` (obrigatório)
: O caminho absoluto no dispositivo, incluindo o nome do arquivo. Caminhos dentro de `/proc/`, `/sys/`, `/dev/` e `/run/`
  são recusados.

`client_id`, `group_id`
: Um dispositivo ou [grupo de clientes](/docs/devices/client-groups/) de destino. Repita a parte para incluir mais.

`tags`
: Em vez de IDs, envia para dispositivos por tag, em JSON: `{"tags": ["linux"], "operator": "AND"}`.

`force`
: `true` substitui um arquivo existente. Padrão `false`: um arquivo existente é ignorado.

`sync`
: `true`: se o arquivo existir, substitui-o só quando os checksums MD5 forem diferentes e aplica `mode`, `user` e `group` a
  ele. Um arquivo ausente é criado normalmente.

`mode` (só Unix)
: O modo do arquivo em octal, como `0644`. Padrão `0764`.

`user`, `group` (só Unix)
: O dono e o grupo. Padrão: o usuário que executa o cliente Procy e o grupo dele.

O servidor responde assim que recebe o arquivo. Isso não significa que todos os dispositivos já o tenham.

### Acompanhar os resultados {#follow-the-results}

Cada dispositivo informa sucesso ou falha. Para acompanhar ao vivo, abra o WebSocket `/api/v1/ws/uploads`; ele entrega
mensagens de todos os envios que acontecem enquanto ele está aberto, por exemplo:

```json
{
  "client_id": "89C4AB76-D90A-555C-85BF-9F8770A3036F",
  "uuid": "482ae29e-d372-4d21-8cb4-58d75482b7e1",
  "filepath": "/etc/nginx/nginx.conf",
  "size": 17118,
  "message": "file successfully copied to destination",
  "status": "success"
}
```

`uuid` corresponde ao ID retornado pela requisição de envio. Os erros vêm no mesmo formato, com `"status": "error"` e o
motivo em `message`. O servidor não guarda essas mensagens, mas o **Log de auditoria** registra cada envio e o resultado dele
por dispositivo.

**Auto-hospedado:** para testar o WebSocket em um navegador, defina `enable_ws_test_endpoints = true` em `[server]`, reinicie o
`rportd` e abra `/api/v1/test/uploads/ui`.

## Para onde os arquivos podem ir {#where-files-may-go}

No Linux, o cliente Procy roda como o usuário sem privilégios `rport`, então só consegue gravar onde esse usuário pode. Mover um
arquivo para uma pasta protegida ou alterar o dono dele exige regras de sudo. A opção do instalador **Ativar permissão de sudo
para a transferência de arquivos** (`-b`) cria estas:

```text
# /etc/sudoers.d/rport-filereception
# Permite que o cliente Procy altere o dono dos arquivos que recebeu do servidor
rport ALL=NOPASSWD: /usr/bin/chown * /var/lib/rport/filepush/*_rport_filepush
# Permite que o cliente Procy mova os arquivos recebidos para qualquer pasta
rport ALL=NOPASSWD: /usr/bin/mv /var/lib/rport/filepush/*_rport_filepush *
```

Restrinja-as se o dispositivo só deve receber arquivos em algumas pastas.

Seja o que for que as regras de sudo permitam, o cliente se recusa a gravar nas pastas listadas em `[file-reception] protected` do
`rport.conf` dele. A lista contém [padrões glob](https://en.wikipedia.org/wiki/Glob_(programming)) e se aplica à
pasta e ao caminho do arquivo:

```toml
[file-reception]
  ## Receber os arquivos enviados pelo servidor.
  enabled = true
  ## Padrão no Linux
  protected = ['/bin', '/sbin', '/boot', '/usr/bin', '/usr/sbin', '/dev', '/lib*', '/run']
  ## Padrão no Windows
  #protected = ['C:\Windows\', 'C:\ProgramData']
```

Por exemplo, `/bin` recusa `/bin/yourfile.txt`, mas não `/etc/bin/yourfile.txt`, e `C:\Windows\*.exe` recusa
`C:\Windows\program.exe`, mas não `C:\Windows\program.txt`.

Para impedir que um dispositivo receba arquivos, defina `[file-reception] enabled = false` e reinicie o cliente.
