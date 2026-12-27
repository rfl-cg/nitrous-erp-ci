# Avisos de terceiros

Este arquivo lista o código e os dados de outros projetos de que o Nitrous ERP derivou partes. Cada um tem a sua licença: as seções 1 e 2 são **MIT**, e a seção 3 é **BSD de 3 cláusulas**. Ambas exigem manter o aviso de direitos autorais e o texto da licença junto do código derivado. A regra para novas adaptações está na seção 4.

## 1. Calculadoras da Receita Federal (Reforma Tributária do Consumo)

Repositórios públicos de `github.com/ReceitaFederal`. Copyright (c) 2026 Receita Federal do Brasil. Licença MIT.

| Repositório (commit estudado) | O que foi derivado | Onde está no Nitrous ERP |
|---|---|---|
| `calculadora-rtc-regime-regular` (`f1eebd7`, versão 1.7.2) | **Dados**: CST, classificações tributárias (cClassTrib), tratamentos tributários (expressões), percentuais de redução, fundamentações legais, anexos e NCM aplicáveis, alíquotas de referência e ad valorem, NBS, indicadores de operação e vínculo NBS × cIndOp. **Regras**: cálculo de CBS/IBS (alíquota, redução, base, diferimento, arredondamento HALF_EVEN com valor publicado), base de cálculo unificada da NF-e/NFC-e e da NFS-e, memória de cálculo; exemplos e casos de teste usados como testes dourados. | `api/migrations/0118`–`0121` (gerados por `scripts/ibscbs-importar-receita.py`), `api/internal/fiscal/ibscbs/` (`tributo.go`, `calculo.go`, `base.go`, `expressao.go`), `api/internal/fiscal/ibscbs/testdata/receita/` (entradas de teste copiadas da Receita) e `dourado_test.go` (valores esperados das asserções dos testes dela) |
| `calculadora-rtc-simples-nacional` (`a926d5a`) | **Dados**: as tabelas do Simples Nacional (regimes de apuração, enquadramento por CRT, tipos de receita bruta, atividades, transição de compra governamental) estão nas migrations Flyway do repositório `regime-regular`, que é de onde saem. **Regras** (portadas de `SimplesNacionalCalculoService`, com os mesmos casos de teste como testes dourados): cálculo do evento de tributação do Simples (NT 2026.005). | `api/migrations/0121`, `api/internal/fiscal/ibscbs/simples.go`, `simples_test.go` |
| `calculadora-rtc-gerador-danfse` (`8d79e6b`) | **Modelo do XML da NFS-e, ordem dos blocos, rótulos e mapeamentos de códigos** do DANFSe v1.02 (NT 008), incluindo o bloco «TRIBUTAÇÃO IBS / CBS», as regras de truncamento, de PIS/COFINS retidos e da linha de totais aproximados. Reescritos em Go com `decimal` e HTML; o renderizador PDF (Folio) e a tabela de municípios **não** foram copiados. | `api/internal/fiscal/danfse/` (`modelo.go`, `formato.go`, `apresentacao.go`) |

Texto da licença (idêntico nos três repositórios):

```
MIT License

Copyright (c) 2026 Receita Federal do Brasil

Permission is hereby granted, free of charge, to any person obtaining a copy
of this software and associated documentation files (the "Software"), to deal
in the Software without restriction, including without limitation the rights
to use, copy, modify, merge, publish, distribute, sublicense, and/or sell
copies of the Software, and to permit persons to whom the Software is
furnished to do so, subject to the following conditions:

The above copyright notice and this permission notice shall be included in all
copies or substantial portions of the Software.

THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR
IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF MERCHANTABILITY,
FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT. IN NO EVENT SHALL THE
AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY CLAIM, DAMAGES OR OTHER
LIABILITY, WHETHER IN AN ACTION OF CONTRACT, TORT OR OTHERWISE, ARISING FROM,
OUT OF OR IN CONNECTION WITH THE SOFTWARE OR THE USE OR OTHER DEALINGS IN THE
SOFTWARE.
```

## 2. gonfe

`github.com/mschunke/gonfe` (`b41e720`). Copyright (c) 2026 mschunke. Licença MIT. **Nenhum código foi copiado**; o projeto foi lido só como referência de convenções (decimais de escala fixa, assinatura sem reserializar, ordem do XSD). Se algo for portado no futuro, o texto abaixo deve ser mantido. (X-17, `fiscal/validar.go`: a lista de regras da NFC-e e de totais foi tirada do `nfe/validar.go` como **ideia**; o código é nosso, em `decimal`, e nada foi copiado.)

```
MIT License

Copyright (c) 2026 mschunke

Permission is hereby granted, free of charge, to any person obtaining a copy
of this software and associated documentation files (the "Software"), to deal
in the Software without restriction, including without limitation the rights
to use, copy, modify, merge, publish, distribute, sublicense, and/or sell
copies of the Software, and to permit persons to whom the Software is
furnished to do so, subject to the following conditions:

The above copyright notice and this permission notice shall be included in all
copies or substantial portions of the Software.

THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR
IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF MERCHANTABILITY,
FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT. IN NO EVENT SHALL THE
AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY CLAIM, DAMAGES OR OTHER
LIABILITY, WHETHER IN AN ACTION OF CONTRACT, TORT OR OTHERWISE, ARISING FROM,
OUT OF OR IN CONNECTION WITH THE SOFTWARE OR THE USE OR OTHER DEALINGS IN THE
SOFTWARE.
```

## 3. go-pkcs12 (leitor de certificado A1)

`software.sslmate.com/src/go-pkcs12` v0.7.4 (repositório `github.com/SSLMate/go-pkcs12`, módulo `software.sslmate.com/src/go-pkcs12`). Copyright (c) 2015, 2018, 2019 Opsmate, Inc.; parte do código é de The Go Authors (copyright de 2009). Licença BSD de 3 cláusulas.

**O que foi derivado:** cópia adaptada do pacote, em `api/internal/fiscal/pfx/` (`pkcs12.go`, `safebags.go`, `crypto.go`, `mac.go`, `pbkdf.go`, `bmp-string.go`, `errors.go`, `internal/rc2/`), para ler PKCS#12 em BER (a biblioteca original só lê DER). As mudanças principais estão em `unmarshal` (`pkcs12.go`, conversão de BER para DER) e em `ber.go` (novo); além delas, `pkcs12.go`, `safebags.go`, `crypto.go` e `mac.go` têm ajustes nossos (limites de tamanho e de iterações, MAC ausente, erros de senha), e `pbkdf.go`, `bmp-string.go`, `errors.go` e `internal/rc2/` são quase ou totalmente o código original (o `rc2_test.go` do mesmo pacote traz os vetores da RFC 2268 no formato do teste do `golang.org/x/crypto`, BSD, Copyright 2015 The Go Authors; os casos de erro de `New` são nossos). `ler.go` (`decodeAll`, adaptado de `DecodeChain`, mais a leitura de PEM) é nosso sobre código derivado. Os arquivos copiados trazem o aviso de origem no cabeçalho; `ber.go`, `orcamento.go` e `fixture.go` (só testes) são nossos. O arquivo `api/internal/fiscal/pfx/LICENSE` é a cópia da licença que acompanha a derivação.

Texto da licença (cópia de `api/internal/fiscal/pfx/LICENSE`, sem alteração):

```
Copyright (c) 2015, 2018, 2019 Opsmate, Inc. All rights reserved.
Copyright (c) 2009 The Go Authors. All rights reserved.

Redistribution and use in source and binary forms, with or without
modification, are permitted provided that the following conditions are
met:

   * Redistributions of source code must retain the above copyright
notice, this list of conditions and the following disclaimer.
   * Redistributions in binary form must reproduce the above
copyright notice, this list of conditions and the following disclaimer
in the documentation and/or other materials provided with the
distribution.
   * Neither the name of Google Inc. nor the names of its
contributors may be used to endorse or promote products derived from
this software without specific prior written permission.

THIS SOFTWARE IS PROVIDED BY THE COPYRIGHT HOLDERS AND CONTRIBUTORS
"AS IS" AND ANY EXPRESS OR IMPLIED WARRANTIES, INCLUDING, BUT NOT
LIMITED TO, THE IMPLIED WARRANTIES OF MERCHANTABILITY AND FITNESS FOR
A PARTICULAR PURPOSE ARE DISCLAIMED. IN NO EVENT SHALL THE COPYRIGHT
OWNER OR CONTRIBUTORS BE LIABLE FOR ANY DIRECT, INDIRECT, INCIDENTAL,
SPECIAL, EXEMPLARY, OR CONSEQUENTIAL DAMAGES (INCLUDING, BUT NOT
LIMITED TO, PROCUREMENT OF SUBSTITUTE GOODS OR SERVICES; LOSS OF USE,
DATA, OR PROFITS; OR BUSINESS INTERRUPTION) HOWEVER CAUSED AND ON ANY
THEORY OF LIABILITY, WHETHER IN CONTRACT, STRICT LIABILITY, OR TORT
(INCLUDING NEGLIGENCE OR OTHERWISE) ARISING IN ANY WAY OUT OF THE USE
OF THIS SOFTWARE, EVEN IF ADVISED OF THE POSSIBILITY OF SUCH DAMAGE.
```

## 4. Go-PDF (PDF do DANFE e da NFC-e)

- `github.com/go-pdf/fpdf` v0.9.0 — dependência Go para gerar os PDFs do DANFE e da NFC-e. Licença MIT.

```
MIT License

Copyright (c) 2021 The Go-PDF authors
Copyright (c) 2020 David Barnes
Copyright (c) 2017 Kurt Jung and contributors acknowledged in the documentation

Permission is hereby granted, free of charge, to any person obtaining a copy
of this software and associated documentation files (the "Software"), to deal
in the Software without restriction, including without limitation the rights
to use, copy, modify, merge, publish, distribute, sublicense, and/or sell
copies of the Software, and to permit persons to whom the Software is
furnished to do so, subject to the following conditions:

The above copyright notice and this permission notice shall be included in all
copies or substantial portions of the Software.

THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR
IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF MERCHANTABILITY,
FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT. IN NO EVENT SHALL THE
AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY CLAIM, DAMAGES OR OTHER
LIABILITY, WHETHER IN AN ACTION OF CONTRACT, TORT OR OTHERWISE, ARISING FROM,
OUT OF OR IN CONNECTION WITH THE SOFTWARE OR THE USE OR OTHER DEALINGS IN THE
SOFTWARE.
```

## 5. qrcode-generator (tabelas do QR Code)

- `qrcode-generator` v1.5.2 — tabelas de alinhamento e blocos Reed–Solomon das versões 11 a 26 (nível M), e referências de teste, em `api/internal/platform/qr/`. Licença MIT.

```
MIT License

Copyright (c) 2009 Kazuhiko Arase

Permission is hereby granted, free of charge, to any person obtaining a copy
of this software and associated documentation files (the "Software"), to deal
in the Software without restriction, including without limitation the rights
to use, copy, modify, merge, publish, distribute, sublicense, and/or sell
copies of the Software, and to permit persons to whom the Software is
furnished to do so, subject to the following conditions:

The above copyright notice and this permission notice shall be included in all
copies or substantial portions of the Software.

THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR
IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF MERCHANTABILITY,
FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT. IN NO EVENT SHALL THE
AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY CLAIM, DAMAGES OR OTHER
LIABILITY, WHETHER IN AN ACTION OF CONTRACT, TORT OR OTHERWISE, ARISING FROM,
OUT OF OR IN CONNECTION WITH THE SOFTWARE OR THE USE OR OTHER DEALINGS IN THE
SOFTWARE.
```

## 5A. laravel-boleto (posições dos layouts CNAB)

- `eduardokum/laravel-boleto` (https://github.com/eduardokum/laravel-boleto, branch `master` consultado em 28/11/2026). Licença MIT. Foi lido como referência: as **posições dos campos** de remessa e retorno (header, segmentos P, Q, R e T, detalhe e trailer), a **composição do nosso número e do campo livre** e os **cálculos dos dígitos verificadores** de Santander, Caixa, Sicoob (que o projeto chama de Bancoob), Sicredi, Banrisul e Banco do Nordeste foram conferidos contra o código dele e contra os retornos de exemplo de `tests/Retorno/files` (só para conferir as posições; nenhum arquivo foi copiado). O código foi reescrito em Go, no desenho do pacote `cnab`.

| Onde está no Nitrous ERP |
|---|
| `api/internal/financeiro/cnab/santander.go`, `caixa.go`, `sicoob.go`, `sicredi.go`, `sicredi400.go`, `banrisul.go`, `bnb.go` (e as funções `mod11Zero`, `dvSicoob` e `duploDigitoBanrisul`) |

```
MIT License

Copyright (c) 2016 Eduardo Gusmão (https://github.com/eduardokum)

Permission is hereby granted, free of charge, to any person obtaining a copy
of this software and associated documentation files (the "Software"), to deal
in the Software without restriction, including without limitation the rights
to use, copy, modify, merge, publish, distribute, sublicense, and/or sell
copies of the Software, and to permit persons to whom the Software is
furnished to do so, subject to the following conditions:

The above copyright notice and this permission notice shall be included in all
copies or substantial portions of the Software.

THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR
IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF MERCHANTABILITY,
FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT. IN NO EVENT SHALL THE
AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY CLAIM, DAMAGES OR OTHER
LIABILITY, WHETHER IN AN ACTION OF CONTRACT, TORT OR OTHERWISE, ARISING FROM,
OUT OF OR IN CONNECTION WITH THE SOFTWARE OR THE USE OR OTHER DEALINGS IN THE
SOFTWARE.
```

## 6. Como manter este arquivo

- Todo código copiado, adaptado ou portado de projeto de terceiros (MIT, BSD ou outra) leva um comentário de origem no próprio arquivo, com o nome do projeto, a URL e a licença.
- O PR que traz esse código acrescenta ou atualiza a seção correspondente aqui, com o texto da licença copiado do `LICENSE` do projeto, sem alteração.
- Só ideias, convenções ou leituras de referência não exigem entrada aqui; quando houver dúvida, registre em `PENDENCIAS.md`.

## 5. Skills de agentes de IA (instruções, não código do produto)

As pastas de `.agents/skills/` foram copiadas sem alteração dos repositórios abaixo, nos commits registrados em `skills-lock.json` (instaladas em 27/11/2026; veja `docs/DESIGN-UI.md` §3). São instruções e scripts para os agentes. Nenhuma delas entra no bundle do app. A licença original de cada uma fica com ela, e o aviso de direitos autorais deve ser mantido.

| Repositório | Licença | Skills |
|---|---|---|
| `nextlevelbuilder/ui-ux-pro-max-skill` | MIT, Copyright (c) 2024 Next Level Builder | `ui-ux-pro-max` |
| `pbakaus/impeccable` | Apache License 2.0 (veja o `NOTICE.md` do repositório) | `impeccable` |
| `imskyleen/animate-ui` | MIT + Commons Clause, Copyright (c) 2025 Elliot Sutton: uso livre como parte de um produto; proibido vender ou redistribuir os componentes em si | `animate-ui` (inclui o `NOTICE.md` dela) |
| `emilkowalski/skills` | MIT, Copyright (c) 2026 Emil Kowalski | `emil-design-eng`, `animate`, `animation-vocabulary`, `animation-performance`, `choreograph`, `find-animation-opportunities`, `improve-animations`, `remove-animations`, `review-animations`, `gestures`, `apple-design`, `mobile-native`, `break-ui`, `pick-ui-library`, `ask-emil` |
| `vercel-labs/agent-skills` | MIT, Copyright (c) Vercel, Inc. | `web-design-guidelines`, `vercel-react-best-practices`, `vercel-composition-patterns`, `vercel-react-view-transitions` |
| `hueyexe/frontend-agent-skills` (commit `2841c07`, copiada em 25/12/2026, só texto; a licença vai em `LICENSE`, na pasta dela) | MIT, Copyright (c) 2026 hueyexe | `information-architecture-navigation` |

Componente que um dia for adaptado dos registries `@shadcn` (MIT) ou `@animate-ui` (MIT + Commons Clause) para o app entra numa seção própria, com a origem citada no arquivo (regra 13).

## 7. Dados públicos embutidos

| Dado | Origem | Observação |
|---|---|---|
| Municípios do Brasil (código, UF, nome; `api/internal/ibge/municipios.tsv`) | IBGE, API de Localidades (<https://servicodados.ibge.gov.br/api/v1/localidades/municipios>), baixada em 29/11/2026 | Dado público do IBGE, sem restrição de uso; origem e `sha256` em `api/internal/ibge/ORIGEM.md`. |
| Mapas do OpenStreetMap (extrato do Brasil, usado nos servidores próprios de rotas e endereços) | OpenStreetMap (<https://www.openstreetmap.org/copyright>), extratos da Geofabrik e dumps do Photon (GraphHopper) | ODbL 1.0, © colaboradores do OpenStreetMap. A atribuição «© colaboradores do OpenStreetMap» aparece no mapa do app. Detalhes em `docs/modulos/mapas-proprios.md` §7. |

## 8. Servidores de mapa próprios (executados, não incorporados)

Valhalla (MIT, <https://github.com/valhalla/valhalla>) e Photon (Apache-2.0, <https://github.com/komoot/photon>) rodam como contêineres separados e falam com a API só por HTTP. Nenhum código deles foi copiado ou adaptado para o repositório; `api/internal/rotas/mapas_proprios.go` é código nosso que apenas consome as respostas JSON documentadas. O `deploy/photon/Dockerfile` baixa o JAR oficial da versão 1.3.0 e confere o sha256.

## 9. Ferramentas de desenvolvimento do web (executadas, não incorporadas)

O lint dos ganchos do React (QUAL-08: `apps/web/eslint.config.js`, guarda `scripts/check-hooks.mjs`) usa três pacotes só em `devDependencies` de `apps/web`, com versão exata. Rodam na máquina do desenvolvedor e na CI local; nenhum código deles foi copiado nem entra no bundle do app.

| Pacote | Versão | Licença |
|---|---|---|
| `eslint` (<https://github.com/eslint/eslint>) | 10.15.0 | MIT, Copyright OpenJS Foundation and other contributors |
| `eslint-plugin-react-hooks` (<https://github.com/facebook/react>) | 7.1.1 | MIT, Copyright (c) Meta Platforms, Inc. and affiliates |
| `@typescript-eslint/parser` (<https://github.com/typescript-eslint/typescript-eslint>), para o ESLint ler TS e TSX | 8.73.0 | MIT, Copyright (c) 2019 typescript-eslint and other contributors |

## 10. Mapa vetorial (MAPA-01)

Bibliotecas instaladas por `pnpm` em `apps/web` (versões fixas em `apps/web/package.json`) e carregadas só nas telas de mapa. Licença **BSD de 3 cláusulas**, nenhum código foi copiado para o repositório. Os arquivos do `maplibre-gl` e do `pmtiles` trazem o aviso de direitos autorais no cabeçalho do bundle.

| Projeto | Versão | Uso |
|---|---|---|
| `maplibre-gl` (<https://github.com/maplibre/maplibre-gl-js>) | 5.24.1 | desenho do mapa em WebGL (`apps/web/src/ui/MapaVetor.tsx`) |
| `pmtiles` (<https://github.com/protomaps/PMTiles>) | 4.3.0 | leitura do arquivo PMTiles por faixas de bytes |
| `@protomaps/basemaps` (<https://github.com/protomaps/basemaps>) | 5.7.2 | camadas e «flavors» do estilo (`apps/web/src/ui/mapa-estilo.ts`) |

Copyright: MapLibre contributors (2023) e Protomaps LLC (2021). Texto da licença (BSD-3-Clause; muda só o titular):

```
BSD 3-Clause License

Copyright (c) 2021 Protomaps LLC (pmtiles e @protomaps/basemaps); 2023 MapLibre contributors (maplibre-gl)

Redistribution and use in source and binary forms, with or without modification, are permitted provided that the following conditions are met:

1. Redistributions of source code must retain the above copyright notice, this list of conditions and the following disclaimer.

2. Redistributions in binary form must reproduce the above copyright notice, this list of conditions and the following disclaimer in the documentation and/or other materials provided with the distribution.

3. Neither the name of the copyright holder nor the names of its contributors may be used to endorse or promote products derived from this software without specific prior written permission.

THIS SOFTWARE IS PROVIDED BY THE COPYRIGHT HOLDERS AND CONTRIBUTORS "AS IS" AND ANY EXPRESS OR IMPLIED WARRANTIES, INCLUDING, BUT NOT LIMITED TO, THE IMPLIED WARRANTIES OF MERCHANTABILITY AND FITNESS FOR A PARTICULAR PURPOSE ARE DISCLAIMED. IN NO EVENT SHALL THE COPYRIGHT HOLDER OR CONTRIBUTORS BE LIABLE FOR ANY DIRECT, INDIRECT, INCIDENTAL, SPECIAL, EXEMPLARY, OR CONSEQUENTIAL DAMAGES (INCLUDING, BUT NOT LIMITED TO, PROCUREMENT OF SUBSTITUTE GOODS OR SERVICES; LOSS OF USE, DATA, OR PROFITS; OR BUSINESS INTERRUPTION) HOWEVER CAUSED AND ON ANY THEORY OF LIABILITY, WHETHER IN CONTRACT, STRICT LIABILITY, OR TORT (INCLUDING NEGLIGENCE OR OTHERWISE) ARISING IN ANY WAY OUT OF THE USE OF THIS SOFTWARE, EVEN IF ADVISED OF THE POSSIBILITY OF SUCH DAMAGE.
```

| Arquivo | Origem | Licença |
|---|---|---|
| `apps/web/public/mapa/fonts/**` (glifos PBF de Noto Sans Regular, Medium e Italic, faixas Latin e pontuação) | `protomaps/basemaps-assets` (copiados sem alteração; texto da licença em `apps/web/public/mapa/fonts/OFL.txt`) | SIL Open Font License 1.1, Copyright 2022 The Noto Project Authors |
| `apps/web/public/mapa/sprites/v4/**` (ícones dos pontos de interesse) | `protomaps/basemaps-assets`, sprites v4 | ícones MIT (`tangrams/icons`), montagem BSD-3 |
| `e2e/fixtures/mapa-teste.pmtiles` (recorte de ~1 km² de Salvador, só para testes) | extraído do build do planeta do Protomaps | dados © colaboradores do OpenStreetMap, ODbL 1.0 (<https://www.openstreetmap.org/copyright>) |

Os mapas mostrados ao usuário trazem sempre o crédito «Protomaps © OpenStreetMap» (a licença ODbL exige).

## 11. Passkey do console (WebAuthn)

Bibliotecas Go usadas pela API (versões fixas em `api/go.mod`); nenhum código foi copiado para o repositório. Somam cerca de 750 KB ao binário da API (de ~140 MB).

| Módulo | Versão | Licença |
|---|---|---|
| `github.com/go-webauthn/webauthn` (conferência do WebAuthn, `api/internal/plataforma/passkey.go`) | 0.18.2 | BSD-3-Clause |
| `github.com/go-webauthn/x` | 0.3.1 | BSD-3-Clause |
| `github.com/google/go-tpm` (atestado TPM, dependência da biblioteca) | 0.9.8 | Apache-2.0 |
| `github.com/fxamacker/cbor` | 2.9.6 | MIT, Copyright (c) 2019-present Faye Amacker |
| `github.com/go-viper/mapstructure` | 2.5.0 | MIT, Copyright (c) 2013 Mitchell Hashimoto |
| `github.com/tinylib/msgp` | 1.6.5 | MIT, Copyright (c) 2014 Philip Hofer |
| `github.com/philhofer/fwd` | 1.2.1 | MIT, Copyright (c) 2014-2015 Philip Hofer |
| `github.com/x448/float16` | 0.8.4 | MIT, Copyright (c) 2019 Montgomery Edwards e Faye Amacker |

Texto da licença do `go-webauthn/webauthn` (o `go-webauthn/x` usa a mesma, BSD-3-Clause):

```
Copyright (c) 2025 github.com/go-webauthn/webauthn authors.

Redistribution and use in source and binary forms, with or without
modification, are permitted provided that the following conditions
are met:

1. Redistributions of source code must retain the above copyright
   notice, this list of conditions and the following disclaimer.
2. Redistributions in binary form must reproduce the above copyright
   notice, this list of conditions and the following disclaimer in the
   documentation and/or other materials provided with the distribution.
3. Neither the name of the copyright holder nor the names of its
   contributors may be used to endorse or promote products derived from
   this software without specific prior written permission.

THIS SOFTWARE IS PROVIDED BY THE COPYRIGHT HOLDERS AND CONTRIBUTORS "AS
IS" AND ANY EXPRESS OR IMPLIED WARRANTIES, INCLUDING, BUT NOT LIMITED TO,
THE IMPLIED WARRANTIES OF MERCHANTABILITY AND FITNESS FOR A PARTICULAR
PURPOSE ARE DISCLAIMED. IN NO EVENT SHALL THE COPYRIGHT HOLDER OR
CONTRIBUTORS BE LIABLE FOR ANY DIRECT, INDIRECT, INCIDENTAL, SPECIAL,
EXEMPLARY, OR CONSEQUENTIAL DAMAGES (INCLUDING, BUT NOT LIMITED TO,
PROCUREMENT OF SUBSTITUTE GOODS OR SERVICES; LOSS OF USE, DATA, OR
PROFITS; OR BUSINESS INTERRUPTION) HOWEVER CAUSED AND ON ANY THEORY OF
LIABILITY, WHETHER IN CONTRACT, STRICT LIABILITY, OR TORT (INCLUDING
NEGLIGENCE OR OTHERWISE) ARISING IN ANY WAY OUT OF THE USE OF THIS
SOFTWARE, EVEN IF ADVISED OF THE POSSIBILITY OF SUCH DAMAGE.
```
