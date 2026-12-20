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
