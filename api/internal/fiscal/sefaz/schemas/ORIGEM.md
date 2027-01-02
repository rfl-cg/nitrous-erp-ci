# Esquemas XSD oficiais da NF-e / NFC-e (modelos 55 e 65, leiaute 4.00)

Baixados em **10/11/2026** (PL 010h em **25/11/2026**) do Portal Nacional da NF-e, seção Documentos › Esquemas XML:
<https://www.nfe.fazenda.gov.br/portal/listaConteudo.aspx?tipoConteudo=BMPFMBoln3w=>.
Cada pacote vem de `https://www.nfe.fazenda.gov.br/portal/exibirArquivo.aspx?conteudo=<id>` (id na tabela abaixo).
O portal responde HTTP 302 em ciclo a quem não devolve cookies (detecção de cookie do ASP.NET): com
`curl -L -c jar -b jar` e um `User-Agent` de navegador a página e os arquivos descem normalmente.

Os arquivos são **os bytes originais** dos pacotes (o `.gitattributes` desliga a normalização de fim de linha
nesta pasta), então o `sha256sum` de cada `.xsd` daqui confere com a coluna abaixo. Nada foi editado,
afrouxado ou copiado de terceiros.

## Como o conjunto foi montado

O Portal publica pacotes **incrementais**: os mais novos (010d em diante) só trazem o que mudou. Por isso o
diretório é plano e montado em camadas, da mais antiga para a mais nova (a mais nova vence):

1. **PL 9q** (19/05/2025): todos os esquemas de serviço (`enviNFe`, `inutNFe`, `consSitNFe`, `consStatServ`, `consReciNFe`, `ret*`, `proc*`).
2. **PL 010d v1.03** (10/07/2026, CNPJ alfanumérico, NT 2026.004 v1.01): `leiauteConsSitNFe`, `leiauteInutNFe`, evento genérico (`envEvento`, `leiauteEvento`, `procEventoNFe`, `retEnvEvento`) e tipos.
3. **PL 010g v1.03** (26/10/2026, NT 2026.006 v1.00 e NT 2026.008 v1.00): `nfe_v4.00.xsd`, `tiposBasico_v4.00.xsd`, `tiposBasico_v1.03.xsd` (eventos) e `xmldsig-core-schema_v1.01.xsd`.
4. **PL 010h v1.03** (13/11/2026, NT 2026.006 v1.00, NT 2026.008 v1.01 e **NT 2026.005 v1.00**, Simples Nacional na Reforma Tributária): `leiauteNFe_v4.00.xsd` (`emit/tpRegimeIBSCBS` C21a e `det/prod/cAtivSN` I17d, mais a grafia «Tributação» nas anotações do ICMS) e `DFeTiposBasicos_v1.00.xsd` (grupo `gTribSN` no item e em `IBSCBSTot`, tipo `TTribSN`).
   Os outros arquivos do 010h (`nfe_v4.00`, `tiposBasico_v4.00`, `tiposBasico_v1.03`, `xmldsig-core-schema_v1.01`) são **idênticos** aos do 010g (mesmo SHA-256).
5. Esquemas de `detEvento` por tipo e a distribuição de DF-e, de pacotes próprios (tabela abaixo).

O conjunto inteiro foi conferido com `xmllint` (cada `.xsd` compila) e é exercitado por
`xsd_oficial_test.go` com os XMLs que o motor realmente gera.

## Pacotes de origem

| Pacote (arquivo) | Título no Portal | id (`conteudo=`) | Tamanho | SHA-256 do ZIP |
|---|---|---|---|---|
| `PL_010h_v1.03.zip` | Schemas XML NF-e - Pacote de Liberação nº 010h v.1.03 - NT 2026.006 v.1.00, NT 2026.008 v.1.01 e NT 2026.005 v.1.00 (Publicado em 13/11/2026) | `YhWikFoTxUo=` | 52038 | `bcbf6b277f79a6983d69016dfe0430f09b8a191997a4706a24938acddc18dc81` |
| `PL_010g_v1.03.zip` | Schemas XML NF-e - Pacote de Liberação nº 010g v.1.03 - NT 2026.006 v.1.00 e NT 2026.008 v.1.00 (publicado em 26/10/26) | `EQhOQMgipXY=` | 49751 | `b329ecbe7e4c05a41bfbc1527f105defb7047328acfeada7c77e1666da485eaf` |
| `PL_010d_v1.03.zip` | Schemas XML NF-e/NFC-e - Pacote de Liberação 010d_v.1.03 (ZIP) CNPJ Alfanumérico - NT 2026.004 v.1.01 (publicado em 10/07/2026) | ` pBOYTXBtbk=` (com espaço inicial, `%20pBOYTXBtbk=` na URL) | 67813 | `45ceefe4dfbbfec93958283b650a2f1e1734784f4770d070b9907754de081d9b` |
| `PL_009q_NT2025_001_v1.00.zip` | Esquema XML NF-e/NFC-e - Pacote de Liberação nº 9q (Novo leiaute da NF-e, NT 2025.001 v.1.00) (ZIP), publicado em 19/05/2025 | `0qRvxtvKcj4=` | 45617 | `82a26d04a778fc214bf8c6c6e5c65ea577721e32ed5efa9a11a80098b8f9802f` |
| `PL_NFeDistDFe_104.zip` | Esquemas XML NF-e - Pacote de Liberação Distribuição de DF-e v.1.04, publicado em 03/07/2026 (ZIP) | `IzuP2y0G6hk=` | 7199 | `9bd6d478dd04770016783a914111f3e2cc794c6a2f2b62ac7243fb101c138740` |
| `Evento_CCe_PL_v1.01.zip` | Esquemas XML NF-e - Pacote de Liberação Evento CCe v1.01 (30/05/2014) (ZIP) | `%200MSTVshMl8=` | 11180 | `c300695ae3344dcb0c000ec806559e7392c54f7be99599274965050112771f77` |
| `Evento_Canc_PL_v1.01_NT_2018_004.zip` | Esquemas XML NF-e / NFC-e - Evento Cancelamento (atualizado em 21/12/2018) (ZIP) | `0Yynu2Ck%20bM=` | 10695 | `71ccd5fcc48f9604a2a8965146df45e3b73e96e87942ab3391be0d55cc0df718` |
| `Evento_CancSubst_v1.01_NT_2018_004.zip` | Esquemas XML NFC-e - Evento Cancelamento por Substituição (atualizado em 21/12/2018) (ZIP) | `6UBZKIOo6qU=` | 11212 | `49a32c2c4dc64413f6ef47ed4756b54121ec56514d5352d6931b9bf43a0706a1` |
| `Evento_ManifestaDest_PL_v1.01.zip` | Esquemas XML NF-e - Pacote de Liberação Evento Manifesta Destinatário v1.01 (30/05/2014) (ZIP) | `Q7x6aqhBAy4=` | 12421 | `05877dd4a4a42ea7e1b251a2c2ecc365d3c73f3a1a9794760486db7cbe2a116e` |

## Arquivos copiados

Origem = pacote cuja cópia ficou no diretório (quando o mesmo arquivo veio idêntico de mais de um pacote, vale o mais novo).

| Arquivo | Origem | SHA-256 do `.xsd` |
|---|---|---|
| `DFeTiposBasicos_v1.00.xsd` | PL_010h_v1.03 | `22cc19e1bb09808ec475d0ad830303699cbf167d630e57023f7d7f1e7c2cb1cc` |
| `consReciNFe_v4.00.xsd` | PL_009q_NT2025_001_v1.00 | `0520356a8ac619c8730f793ed2a955418ce5a138b6811f3a6f2c0e72017002c5` |
| `consSitNFe_v4.00.xsd` | PL_010d_v1.03 | `44d816a725553a0c53508be919629c9235b42c5d41c358a05be8fdf61945f5c1` |
| `consStatServ_v4.00.xsd` | PL_009q_NT2025_001_v1.00 | `20c2cae522ac79ea52353ca66d7595c6616a46a491e561b076145fe8574b8773` |
| `distDFeInt_v1.01.xsd` | PL_NFeDistDFe_104 | `2d95df1430b0f0e2b04c6f29cf6bb69cdb5a392ac52102987653902b9a34ff7a` |
| `e110001_v1.00.xsd` | PL_010h_v1.03 (idêntico no PL_010g_v1.03; X-37, cancelamento de evento da NT 2025.002 RTC, aceita 110300) | `3a46fcc6db6c673ae7bbf9767df5fa99d1f4e5b7fbec6bb9575ae358c95b1616` |
| `e110110_v1.00.xsd` | Evento_CCe_PL_v1.01 | `0a56d7efa780579eb82f28c2069748bad1bf0fdbae57f3c59b0a198cecf3b718` |
| `e110111_v1.00.xsd` | Evento_Canc_PL_v1.01_NT_2018_004 | `56fcdad336b281a9de5e7aae27850bc2c5bd7714e267c891e1b4d0dc227c65da` |
| `e110112_v1.00.xsd` | Evento_CancSubst_v1.01_NT_2018_004 | `73c555577c21a10d9f572efaafe56ad52314b86e98d9ba3a8d679a2750ee944e` |
| `e110300_v1.00.xsd` | PL_010h_v1.03 (idêntico no PL_010g_v1.03; X-37, vinculação da transação de pagamento, NT 2026.006) | `3def9bd3e19dfb3e78688afc540c049dc77f6fb11ae2603d85b6e759a7908fa6` |
| `e210200_v1.00.xsd` | Evento_ManifestaDest_PL_v1.01 | `afe48b729cdefbdf122d1dee81382aa7832b9bdf1596ed4de6c5451070071b98` |
| `e210210_v1.00.xsd` | Evento_ManifestaDest_PL_v1.01 | `ebc9171b9b64192599270cafdf51e13756b09cebce83d2e78ac0140dee4003e7` |
| `e210220_v1.00.xsd` | Evento_ManifestaDest_PL_v1.01 | `636e742e2f6784b8626a8f3b284d3eac01e2ea28a1fb8a56d9d847e5b92abcfd` |
| `e210240_v1.00.xsd` | Evento_ManifestaDest_PL_v1.01 | `e7df7243f0a6d5b7b590e5251b83f34a52d0ec3a68a8e6b398bcb4cfc862b14e` |
| `envEvento_v1.00.xsd` | PL_010d_v1.03 | `e4d61ba81582b5f1f9a2a4b135d33f4c1ec1c8f9138a2343a9abfffa02bb2777` |
| `enviNFe_v4.00.xsd` | PL_009q_NT2025_001_v1.00 | `9ba17a12e3fd6e153bd8676450526ba3bcfc15b75ecb372823826ee827b8c3ef` |
| `inutNFe_v4.00.xsd` | PL_009q_NT2025_001_v1.00 | `d50dd40f010634d8576ad880552a3d186bd4cfe0a4b554f3097dae2cc5c6a59e` |
| `leiauteConsSitNFe_v4.00.xsd` | PL_010d_v1.03 | `646e3a6bd26720b12a1322d5d25181504d82175c3650e14a1120dfb65895b618` |
| `leiauteConsStatServ_v4.00.xsd` | PL_009q_NT2025_001_v1.00 | `cdc0813b5bf0087c7c8510f6ea0c2a367c829d9ea4b44c23533d18d3bcf23375` |
| `leiauteEvento_v1.00.xsd` | PL_010d_v1.03 | `9a48df8603f685653dfde27dbda72e0f47b5d3c13be0090952f1e82f8d2bc476` |
| `leiauteInutNFe_v4.00.xsd` | PL_010d_v1.03 | `e6aa8f817d445cd7796f5bf448ee462598cc00393608ffa038f3a7539de4b184` |
| `leiauteNFe_v4.00.xsd` | PL_010h_v1.03 | `f1bedcdf38e8f6536be2f1a3fb8fb5c27a23364f62a8f7dab0ff884635a000e6` |
| `nfe_v4.00.xsd` | PL_010h_v1.03 | `adce3646c13ceb54922ec3142fc1dc45bd4fb839ac35ad583e86c733c07d27df` |
| `procEventoNFe_v1.00.xsd` | PL_010d_v1.03 | `4263ee5d12e7a731efab126310aba4edb25612e5986a1c5dde0c87e6c6173798` |
| `procInutNFe_v4.00.xsd` | PL_010d_v1.03 | `c71ce9ed656e22161923d77af47839421fa41c63703a064655880fed76e20334` |
| `procNFe_v4.00.xsd` | PL_009q_NT2025_001_v1.00 | `b7af3072ff7398aa557c42bc6d8198dd3c006b1a6ecaad66bc839a5c34cbcb84` |
| `resEvento_v1.01.xsd` | PL_NFeDistDFe_104 | `77bd5c05e336fa2854f8ab71316e07fe30759c5efedf493bb684a77c26af9d55` |
| `resNFe_v1.01.xsd` | PL_NFeDistDFe_104 | `6ca072e27d72d3a74065d3414af669f7ad525f8883a22af89d22da96095856fa` |
| `retConsReciNFe_v4.00.xsd` | PL_010d_v1.03 | `5cc8219feac16f43a21e168ec4cbf8d0dcf8dade5dccf3f07a42f538519129e9` |
| `retConsSitNFe_v4.00.xsd` | PL_010d_v1.03 | `8b7188d6fe9e879ca057bfb68600746c7491d2e092e3dc5121a6cd5aa79272d5` |
| `retConsStatServ_v4.00.xsd` | PL_009q_NT2025_001_v1.00 | `337ceed7f74c0764edbc8a18feacaf8c33f66aa951c46b4b29b561cda7c2f7fb` |
| `retDistDFeInt_v1.01.xsd` | PL_NFeDistDFe_104 | `059c4183e190282851337e80725c6ac4e996736a85077246d8711b3b31406236` |
| `retEnvEvento_v1.00.xsd` | PL_010d_v1.03 | `5eb93a244c5b26c983c08f725f8eafaa1923664a992181b9d78f60cc8523fa72` |
| `retEnviNFe_v4.00.xsd` | PL_009q_NT2025_001_v1.00 | `d58b700f849ea7df9f1d35580ae0de425dfa1e295408c02609b81905b04ce4ce` |
| `retInutNFe_v4.00.xsd` | PL_009q_NT2025_001_v1.00 | `8b5590f79c157510c5f65a43c7325008c01677ebf24e14eef26e4817ea2673a1` |
| `tiposBasico_v1.03.xsd` | PL_010h_v1.03 | `88bae738184e4af32286a4825392adf7da458dc1fa763e2feca3b90708aa7fff` |
| `tiposBasico_v4.00.xsd` | PL_010h_v1.03 | `772619c85723e598840667ca66e7298a250442df47eeb94b397d2a333ce62047` |
| `tiposDistDFe_v1.01.xsd` | PL_NFeDistDFe_104 | `0bc215b9bda6422e37c2c28b80590b4c5ba3041f0db85ca17ebba61edadd7547` |
| `xmldsig-core-schema_v1.01.xsd` | PL_010h_v1.03 | `f56744a5f51c03f027de13f39f869307091781a9ef1d91b1ebe14719ce28e1ac` |

## O que ficou de fora, e por quê

- **Envelopes específicos de evento** (`envEventoCancNFe`, `envCCe`, `envConfRecebto`, `envEventoCancSubst` e seus `leiaute*`/`proc*`/`ret*`): são de 2011 a 2018 e não servem mais.
  O `Id` deles é `ID[0-9]{52}` e o CNPJ só numérico, o que reprova chave e CNPJ alfanuméricos; e os leiautes `CCe` e `ConfRecebto` redefinem `TCOrgaoIBGE`, que o `tiposBasico_v1.03.xsd` atual já define (o conjunto nem compila).
  O leiaute vigente valida **todo** evento pelo envelope genérico `envEvento_v1.00.xsd` (`Id` `ID[0-9]{12}[0-9A-Z]{12}[0-9]{28}`) e o `detEvento` pelo esquema do tipo (`e<tpEvento>_v1.00.xsd`). É o que `sefaz/xsd.go` faz.
- `retEnvConfRecebto_v1.00.xsd`: Latin-1 sem declaração de encoding no ZIP oficial; o `xmllint` recusa. Não é usado.
- Eventos da Reforma Tributária (`Eventos_RTC.zip`, NT 2025.002 v1.40), `e110001`/`e110300` do 010g/010h, `e412140` do 010h (Tributação do Simples Nacional, NT 2026.005: evento gerado pelo Fisco, «implementação futura») e `CadConsultaCadastro` do 010d: o motor ainda não os usa. SHA-256 do `Eventos_RTC.zip` examinado: `a4c57ce95b225cd8852f90bd6c39ca28ae551636ff3f67eb2602b9fa847129b2`.
- Pacotes 010a/010b/010c/010e/010f: superados pelo 010d/010g/010h (só o leiaute da NFe, sem serviços); examinados e descartados. 010f v1.04: `b8589490a58a09a993a80e6ac4d7ed10f20892061ecfc56719337098d4b95998`; 010e v1.02: `d44ae5aa6a0d1cabf6235d2d2d47b75be5dd87bc6b90a7ec3dcec99c3d41bda1`.
- 010g v1.03: superado pelo 010h; o `leiauteNFe` (`e8470f5d…c0f5`) e o `DFeTiposBasicos` (`2da0785a…49f2`) dele saíram do diretório.

## Como usar

`NITROUS_FISCAL_SCHEMAS_DIR` (ou `sefaz.Config.DiretorioSchemas`) aponta para este diretório; o `xmllint` valida antes de qualquer envio.
Esquemas de entrada usados pelo motor: `nfe_v4.00`, `enviNFe_v4.00`, `inutNFe_v4.00`, `consSitNFe_v4.00`, `consStatServ_v4.00`, `consReciNFe_v4.00`, `envEvento_v1.00` e `e110110`/`e110111`.
Para a manifestação do destinatário (X-05b): `envEvento_v1.00` + `e210200`/`e210210`/`e210220`/`e210240`; basta incluir os tipos em `esquemasDetEvento` (`sefaz/xsd.go`). Distribuição de DF-e: `distDFeInt_v1.01`.

## Atualização

Quando o Portal publicar pacote novo: baixe num diretório vazio, confira as datas e as NTs, compare `leiauteNFe_v4.00.xsd` e `tiposBasico_*.xsd`,
sobreponha **somente** o que o pacote traz, atualize as tabelas acima e rode `go test ./internal/fiscal/sefaz/` (o `TestXSDOficialConjuntoCompila` falha se algum esquema deixar de compilar).


## Consulta Cadastro (X-23)

O XSD de entrada e suas duas dependências foram extraídos de `PL_010d_v1.03.zip`, na pasta
`PL_010d_v1.03/CadConsultaCadastro/`. A cópia mantém o subdiretório e os tipos básicos próprios
do serviço, junto com os bytes originais. Com `NITROUS_FISCAL_SCHEMAS_DIR`, use a mesma estrutura
com `CadConsultaCadastro/` sob o diretório configurado.

| Arquivo em `CadConsultaCadastro/` | SHA-256 |
|---|---|
| `consCad_v2.00.xsd` | `8e5cfa3386c1e61999fc290ad0c3cf166258125447c53a342bea5036524b0fc0` |
| `leiauteConsultaCadastro_v2.00.xsd` | `85e613e63109398d79561bd2d7c372c62fdd033bde537c2c74cd2abaed9b5d9d` |
| `tiposBasico_v1.03.xsd` | `0822f1b36b535dc090df244409cd9d8b86628950236e79f5b716ec2b1a208c1a` |

## MDF-e (modelo 58), pasta `mdfe/` (MDFE-01, 02/12/2026)

Pacote oficial do **leiaute 3.00** do MDF-e, baixado em 02/12/2026 do Portal do MDF-e (SVRS):
<https://dfe-portal.svrs.rs.gov.br/Mdfe/Documentos>, arquivo `PL_MDFe_300b_NT012025_1.04.zip`
(SHA-256 `fc53c880bd757d5b03b79de15dd7687259dfbfa38fed85e9ebb9c638b93854cc`; a pasta interna do zip se chama
`PL_MDFe_300b_NT012025_1.05`). É o pacote completo (41 arquivos) e o mais novo da lista do Portal; os 41 `.xsd` estão aqui,
com os bytes originais. Documentos de apoio lidos: MOC 3.00b (Visão Geral e Anexo I, leiaute e regras de validação) e a
NT 2026.001 v1.00 (CIOT só para prestador de serviço de transporte, `tpEmit` 1 ou 3, ou `tpEmit` 2 com `tpTransp`; não
vale para carga própria sem `tpTransp`, que é o que o Nitrous emite).
Serviços (SVRS, versão 3.00): <https://dfe-portal.svrs.rs.gov.br/Mdfe/Servicos>; só os endereços de **homologação** estão em
`../urls.json` (a produção fica bloqueada no código, `ErrMDFeProducaoBloqueada`).
Observação: o `Id` do `infMDFe` neste pacote ainda é `MDFe[0-9]{44}` (CNPJ alfanumérico não passa na chave).
