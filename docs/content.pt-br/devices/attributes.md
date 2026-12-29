---
title: "Tags e rótulos de dispositivos"
weight: 40
slug: attributes
source_hash: 4016f3af899002e0e73b928545e94fce2f2596702b30b6207066ed8d70bd279e
---
{{< toc >}}

Tags e rótulos descrevem os seus dispositivos para que você possa encontrá-los, filtrá-los e agrupá-los. Esta página mostra como defini-los na
interface web, no dispositivo e pela API. Ela vale para o Procy hospedado e para servidores auto-hospedados.

- **Tags** são palavras isoladas: `["win", "server", "vm"]`.
- **Rótulos** são pares de chave e valor: `{"country": "France", "city": "Lille", "datacenter": "OVH"}`.

O Procy mantém as tags e os rótulos de um dispositivo no servidor. O arquivo de atributos de um dispositivo novo os define na primeira conexão;
depois disso, você os altera no site ou pela API, esteja o dispositivo online ou não. Use-os nas regras de
[grupos de dispositivos](/docs/devices/client-groups/), por exemplo para dar a uma equipe acesso a todos os dispositivos com a tag
`workstation`. Veja [Quem pode acessar um dispositivo](/docs/devices/who-can-reach-a-device/).

## Na interface web {#in-the-web-interface}

Abra o dispositivo, vá até a aba **Visão geral** e escolha **Editar** no cartão **Tags e rótulos**. Ali você pode adicionar, alterar
e remover tags e rótulos, também enquanto o dispositivo está offline.

A alteração vale na hora, por exemplo para definir em quais grupos de dispositivos o dispositivo está. Quando o dispositivo está online, o Procy
também grava a alteração no arquivo de atributos dele. Isso é feito na base do melhor esforço: se falhar, a alteração no servidor prevalece.

## No dispositivo {#on-the-device}

O arquivo de atributos de um dispositivo novo define as primeiras tags e rótulos dele. O arquivo é um JSON definido com `attributes_file_path`
na seção `[client]` do `rport.conf`. O instalador usa `/var/lib/rport/client_attributes.json` no Linux e
`C:\Program Files\rport\client_attributes.json` no Windows, e grava a cidade e o país do dispositivo como rótulos quando
consegue descobri-los.

```toml
[client]
  attributes_file_path = "/var/lib/rport/client_attributes.json"
```

```json
{
  "tags": ["win", "server", "vm"],
  "labels": {
    "country": "France",
    "city": "Lille",
    "datacenter": "OVH"
  }
}
```

Sem um arquivo de atributos, você pode definir as primeiras tags, mas não rótulos, com `tags = ['win', 'server']` na seção `[client]`
do `rport.conf`. `attributes_file_path` tem precedência quando os dois estão definidos.

{{< hint type=important title="Só na primeira conexão" >}}
O Procy lê as tags e os rótulos que um dispositivo informa só na primeira vez que vê o dispositivo. Depois disso, editar o
arquivo de atributos ou `tags =` no dispositivo não os altera, nem mesmo depois de uma reinicialização. Altere-os no site ou
pela API. Como o dispositivo não pode alterá-los, tags e rótulos são seguros para usar em grupos de dispositivos que dão acesso
ou [exigem aprovação](/docs/remote-access/access-requests/).
{{< /hint >}}

Um dispositivo excluído no servidor que se conecta de novo conta como novo: o arquivo dele define as tags e os rótulos outra vez. O Procy
mantém o arquivo próximo dos valores do servidor gravando nele as alterações enquanto o dispositivo está online.

## Pela API {#through-the-api}

Envie as novas tags e os novos rótulos completos para `PUT /api/v1/clients/{client_id}/attributes`. Atualizações parciais não são
suportadas:

```shell
curl -s -u admin@example.com:$TOKEN -X PUT https://procy.sh/api/v1/clients/web-01/attributes \
  -H 'Content-Type: application/json' \
  --data-raw '{"tags": ["linux", "web"], "labels": {"city": "Lille"}}'
```

`GET /api/v1/clients/{client_id}/attributes` os retorna. Os dois funcionam com o dispositivo online ou não. O servidor
salva a alteração e depois a envia ao dispositivo, se ele estiver conectado.

## Filtragem {#filtering}

Filtre a lista de dispositivos por tags e rótulos com `filter[tags]` e `filter[labels]`. Os rótulos são comparados no formato
`key: value`. `*` funciona como curinga:

```text
GET /api/v1/clients?filter[tags]=server
GET /api/v1/clients?filter[tags]=ser*
GET /api/v1/clients?filter[tags]=and(Linux,Datacenter 4)
GET /api/v1/clients?filter[labels]=city: Cologne
GET /api/v1/clients?filter[labels]=*: Cologne
```

Codifique os espaços na URL como `%20`. `GET /api/v1/client-tags` lista todas as tags com os dispositivos que as têm. Veja todos os filtros na
[referência da API](/docs/api/).
