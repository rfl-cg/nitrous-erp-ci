# Esquemas oficiais NFS-e — consulta em 09/11/2026

Fontes primárias: [produção](https://www.gov.br/nfse/pt-br/biblioteca/documentacao-tecnica/documentacao-atual) e [produção restrita](https://www.gov.br/nfse/pt-br/biblioteca/documentacao-tecnica/producao-restrita). Ambos declaram XML `versao="1.01"`, mas têm estruturas diferentes.

| Ambiente | Pacote oficial | SHA-256 do ZIP original |
|---|---|---|
| Produção | [NFSe-ESQUEMAS_XSD-v1.01-20260209](https://www.gov.br/nfse/pt-br/biblioteca/documentacao-tecnica/documentacao-atual/nfse-esquemas_xsd-v1-01-20260209.zip/@@download/file) | `e7935cbd9470527c6cc32984c1b2263e614183bf0139ce2733eaaed2de9a8072` |
| Homologação | [NFSe-ESQUEMAS_XSD-PRODREST-v1.01-20261020](https://www.gov.br/nfse/pt-br/biblioteca/documentacao-tecnica/producao-restrita/esquemas_prod_restrita_20261020.zip/@@download/file) | `25fdcecc651a67a216496ab10d7566631e6ed10f721e37d62c7845dadb0ea267` |

Extraídos sem alterações de conteúdo; Git normaliza fins de linha para LF. De produção foi mantida somente `Schemas/1.01/`; de homologação, todo o pacote. Os ZIPs foram obtidos pelo sufixo Plone `/@@download/file` (a URL direta respondeu 403). Não há XSD artificial nestes diretórios. Incluem as dependências de tipos e XMLDSig, sem resolução pela rede.

## Compatibilidade do validador

O pacote **de produção** possui em `tiposSimples_v1.01.xsd`, `TSSerieDPS`, o padrão `^0{0,4}\d{1,5}$`. XML Schema 1.0/libxml2 considera `^` e `$` caracteres literais; por isso rejeita a série numérica `1`. O XSD de homologação não tem esse problema.

`nfse.ValidarXSD` troca **apenas esse padrão**, na cópia temporária do esquema de produção, por `0{0,4}[0-9]{1,5}`. Os arquivos oficiais versionados e embutidos permanecem intactos. O domínio também restringe a série a inteiro de 1 a 89999 e o Id a cinco posições. Esta é uma adaptação local documentada, não uma errata publicada pelo governo. Testes validam DPS reais nos dois pacotes e rejeitam cruzamento de ambientes. Reavaliar ao atualizar o pacote oficial.

O `TSIdPedRegEvt` tem documentação mencionando sequência, mas `maxLength=59` e o padrão efetivo exigem `PRE` + chave(50) + evento(6). O gerador segue a restrição efetiva; `001` aparece somente no Id `EVT` de retorno (62 posições). Conferir isso na homologação real.

## Atualização

Não substitua um pacote pelo outro somente porque a versão XML coincide. Confirme as datas no portal, confira o hash do ZIP e execute os testes dos dois ambientes, assinatura e cancelamento. O runtime requer `xmllint`/libxml2; ausência bloqueia o envio. A correção temporária da série deve ser revisada a cada atualização.

## Leiaute 1.02 (`v1.02/`, consulta em 23/12/2026)

[esquemas-xsd-v1.02-20261208](https://www.gov.br/nfse/pt-br/biblioteca/documentacao-tecnica/documentacao-atual/esquemas-xsd-v1.02-20261208.zip/@@download/file) (produção) e [esquemas-xsd-producao-restrita-20261208](https://www.gov.br/nfse/pt-br/biblioteca/documentacao-tecnica/producao-restrita/esquemas-xsd-producao-restrita-20261208.zip/@@download/file) têm os mesmos bytes: SHA-256 `1674752917cda3f7d7ba318c4550e2dd9a1c5af93009680f24f42616db4529e3`. Por isso há um diretório só, para os dois ambientes. Os arquivos ficam com os bytes do pacote (sem normalização de fim de linha, ver `.gitattributes`); `TestEsquemas102SaoOsOficiais` confere:

| Arquivo | SHA-256 |
|---|---|
| `CNC_v1.00.xsd` | `eec2bfbf7b00e1b098f72d097a2d7a1bb103340ccd760bdfea1d539a5f7b6826` |
| `DPS_v1.02.xsd` | `9a63a03fc220eb1859075354fd32e7acd96c0903ee905c5dd0ca928074c25a07` |
| `evento_v1.02.xsd` | `72152f2610bc515d3b7a7ea51def03b2786c09c3c8d57487e7c62493e5de9e38` |
| `NFSe_v1.02.xsd` | `c0ff9343af22ba9672882eddffa1f0c8a5718da6aa00e644dfbb436088898d90` |
| `pedRegEvento_v1.02.xsd` | `4577cd8b7ecfa97cf7feb48b34be9c03c67732895768528cc7d7833f37357a03` |
| `tiposCnc_v1.02.xsd` | `9c71b0764f40c4e0265ce4175e31b8f1654880fbd2f5739fc7c2b44981b709f8` |
| `tiposComplexos_v1.02.xsd` | `e54883863f2add2dd7e14586cfc56519e2a79422e0d8bca113e962b921effe77` |
| `tiposEventos_v1.02.xsd` | `4e9ddebf9b88fc1841bda6658d8fce74a86041609372eb73b2add73bfc20faf0` |
| `tiposSimples_v1.02.xsd` | `62b3de90b9678a587b00da737866399157c11368e3a673686d6ea65f275b9a6a` |
| `xmldsig-core-schema.xsd` | `8c9792a056aedcadfc95bf16f2d7448a35da40df71533e20aea37d0329980c48` |

O `TSSerieDPS` do 1.02 não tem `^` nem `$`: o ajuste temporário da série é só do 1.01 de produção.
