#!/usr/bin/env node
// Guarda TEST-27: os helpers de preparo dos E2E moram em e2e/tests/helpers/empresa.ts (`cadastrarEmpresa`, `apiLogada`, `entrar`)
// e em e2e/tests/datas.ts (`hoje`, `somarDias`, `diaDe`). Escrever a função de novo num spec (ou em outro helper) reprova: eram 29 cópias, e cada
// uma podia mudar a senha, o fuso ou a espera sem ninguém ver. Precisa de outro comportamento? Passe a opção ao helper (`OpcoesEntrar`,
// `OpcoesApiLogada`, `OpcoesCadastrar`). `const hojeBR =` e `const somaDias =` são as cópias das datas; importar com `as` não conta.
// TEST-37: e-mail de empresa/usuário feito só com o relógio (`${Date.now()}@nitrous.test`) também reprova. Os specs de toque rodam nos
// 6 perfis em paralelo e o e-mail é a chave do cadastro: dois perfis no mesmo milissegundo viravam a mesma empresa. Use `emailUnico(prefixo, info)`
// de helpers/empresa.ts. A linha que já tem `project.name`, `perfil` ou `emailUnico` passa.
// TEST-34: o gesto de dedo (`Input.dispatchTouchEvent`) e o `centro(locator)` moram em e2e/tests/helpers/toque.ts (`centro`, `dedo`, `arrastar`);
// escrever o toque de novo num spec reprova, e esse caso tem teto zero (não entra no teto do arquivo de teto).
// TEST-38: o mesmo vale para a constante de módulo (`const run = Date.now().toString(36)` no topo do spec) usada num e-mail @nitrous.test sem o perfil.
// O describe e o módulo rodam uma vez por arquivo e os perfis de toque os compartilham: o relógio é o mesmo para todos, e workers que carregam o
// módulo no mesmo milissegundo geram a mesma empresa. Só vale nos specs que rodam nos perfis de toque (os `toque` de e2e/playwright.config.ts).
// Use `emailUnico(prefixo, info)` dentro do teste (ou `emailsUnicos(prefixo, info)` no beforeAll, para admin/vendedor/gerente) e guarde o valor.
// Limites conhecidos: a busca é por nome no arquivo inteiro (não segue escopo: um `run` só-relógio num teste marca o `run` de outro); a declaração tem de
// ser de uma linha só; constante derivada de outra (`const b = a + 1`) e valor passado por parâmetro não são seguidos; uma linha com perfil passa mesmo com
// a constante. A linha que já usa `emailUnico`/`emailsUnicos` passa.
// TEST-40: `escolher(page, label, termo, opcao)` (digita no campo e clica na primeira opção) estava copiada em 4 specs; agora é `escolherOpcao` de helpers/campos.ts.
// Só a `function escolher` reprova (o nome é pelo nome, não pela assinatura): os dois `mobile-*` com outra assinatura (`toque, campo, busca, nome`) viraram `escolherOpcaoToque` no TEST-43.
// TEST-41: `folhaCliente`, `folhaPag`, `linhaCat` e `cartaoRascunho` (os localizadores do Modo vendedor: as duas folhas do pedido, a linha do catálogo e o cartão do
// rascunho) estavam escritos em 4 specs; agora moram em helpers/pedido-passos.ts. A cópia reprova pelo nome (`const`/`function`) e também com outro nome, quando é
// uma arrow `const x = (p...) =>` com o mesmo corpo (`getByRole("dialog", { name: "Para quem é o pedido?" })`, `…"Como e quando vai pagar?"`,
// `getByTestId("campo-produto").filter(` ou `getByTestId("campo-rascunho").filter(`). Quer renomear no spec? `import { linhaCat as linha }`. Variável solta de
// dentro do teste (`const folhaCliente = page.getByRole(…)`, sem arrow) é outra coisa e passa. O `cliente-produto` do mobile-campo-apresentacao é outro cartão e passa.
// Limite do TEST-41: com outro nome, só a arrow de uma linha é pega; `function x(p)` ou a arrow quebrada em várias linhas com o mesmo corpo passam.
// TEST-42: o «dia de hoje» do spec vem só de datas.ts (`hoje()`, `somarDias(hoje(), n)`, `somarMeses`). O servidor e o navegador do E2E contam o dia em America/Sao_Paulo
// (`timezoneId` do playwright.config.ts), mas o Node do spec usa o relógio do computador: `new Date().toISOString().slice(0, 10)` é o dia em UTC e das 21h à meia-noite
// de Brasília já é «amanhã»; `getFullYear()`/`getDate()` é o dia do fuso do computador. Reprovam (fora do datas.ts, o dono): (a) o dia de uma data em UTC, `toISOString()` seguido de
// `.slice(0, 10)`, `.substring(0, 10)` ou `.split("T")[0]`, com `Date.now() - 3 * 3600_000` ou sem; (b) `getFullYear()` (a data montada pelo fuso do computador); (c) a cópia de `dia(n)`
// (`const dia = (…) =>` ou `function dia(`). Em vez disso: `hoje()`, `somarDias(hoje(), -n)`, `somarMeses(…)`, `competenciaAtual()` (ano e mês: `.slice(0, 4)`). Quem precisa de
// outro cálculo de calendário o põe em datas.ts, não no spec. Data fixa de teste (nascimento) ou conversão de uma data que não é «hoje» leva `// data:ok motivo` (TEST-72) na linha, na primeira do arquivo ou até 3 acima.
// Limites do TEST-42: só o dia em UTC por `toISOString` e `getFullYear` são pegos; o dia em UTC por outro caminho (`toJSON()`, `getUTC*`, `new Date().toISOString()` guardado numa
// variável e cortado em outra linha, `Intl.DateTimeFormat` sem `timeZone`) e `getDate()`/`getMonth()` sozinhos passam; a conta da linha de baixo não é seguida. `dia` com outro nome
// (`const diaBR = (…) =>`, `diasAtras`) passa; a conta dentro de texto entre aspas também reprova (só comentário é tirado).
// TEST-44: o `toLocaleDateString("sv-SE", { timeZone: "America/Sao_Paulo" })` estava escrito em 29 arquivos (34 linhas). Dava o dia certo (Brasília), mas era a mesma conta de `hoje()` copiada com
// outro fuso: Bahia e São Paulo são UTC-3 o ano todo desde 2019 e dão o mesmo dia (scripts/datas-e2e.test.mjs prova instante a instante). Agora reprova fora de datas.ts:
// `new Date().toLocaleDateString("sv-SE", …)` vira `hoje()`; `new Date(Date.now() ± n * 864e5).toLocaleDateString(…)` vira `somarDias(hoje(), ±n)`; quem recebe um `Date` usa `diaDe(d)`.
// Limite do TEST-44: só a chamada `toLocaleDateString` com o locale `sv-SE` na mesma linha é pega; `Intl.DateTimeFormat("sv-SE", …)` e `toLocaleDateString("en-CA", …)` passam.
// TEST-43: a busca em folha do toque (no toque o campo vira **botão** e a busca abre numa folha com o mesmo nome) estava escrita à mão em 3 `escolher` locais e em 16 sequências
// `getByRole(toque ? "button" : "textbox", { name, exact: true })` + `.click()` + `getByRole("dialog", { name })` + `.fill()` + `getByRole("option")`; agora é `escolherOpcaoToque(page, toque, campo, busca, nome = busca)`
// de helpers/campos.ts (`nome` aceita texto ou regex; clica na primeira opção que bate). Reprova a linha `getByRole(<var> ? "button" : "textbox"` fora de helpers/campos.ts, seja qual for o nome da
// variável (`toque`, `touch`, `hasTouch`, `isMobile`). Quem precisa de passos entre o clique e o preenchimento (o spec usa a caixa da folha depois) leva `// busca:ok motivo` (TEST-72; vale também para o ternário do TEST-46), na linha, na primeira do arquivo ou até 3 acima.
// TEST-46: a segunda forma, a busca do «Cliente» (e de outros campos) escrita com **dois** `getByRole` num ternário (`toque ? page.getByRole("button", { name: "Cliente", … }) : page.getByRole("textbox", { name: "Cliente", … })`,
// na mesma linha ou com o ramo `:` na linha seguinte, nas duas ordens). Reprova fora de helpers/: o dono é `campoBusca` e `caixaBusca` de helpers/campos.ts (os passos entre o clique e o preenchimento ficam entre as duas) ou
// `escolherOpcaoToque`; o Cliente com a espera do cartão é o `escolherCliente` de helpers/pedido-passos.ts.
// Limites do TEST-46: só o ternário de dois `getByRole` (um «button» e um «textbox») é pego; a variável `busca` que chama `getByRole("button")` uma vez, o `if (await botao.count())` (a forma antiga dos specs de produto) e o
// campo escolhido por `getByLabel` sem o ternário passam; o ramo `:` a mais de uma linha do `?` também.
// TEST-51: o `const enviar = async (metodo: "post" | "put", caminho, data) => { …request[metodo](base + "/v1" + p, { headers, data }); expect(ok)…; return json }` estava escrito dentro do teste em 19
// specs (e em mais 5, os de banco, no TEST-50): é o `post`/`put` (e o `get`) que `clienteApi` de helpers/empresa.ts devolve. Reprova fora de helpers/ (sem teto desde o TEST-58): cadastrou a empresa
// por token? `empresaPorApi` (helpers/api-empresa.ts); a conta veio da tela? `apiLogada` (helpers/empresa.ts). Precisa do `get` que também confere o 2xx? `verificarGet: true`.
// TEST-52: o cadastro de empresa escrito à mão num spec (as 7 linhas seguidas: `await P.goto("/cadastro")`, `getByLabel("Nome da empresa").fill(…)`, `"Seu nome"`, `"E-mail"`, `"Senha"`,
// `await criarContaConfirmada(P)`, `await fazerDepois(P)`, com o mesmo `P` em todas) estava em 111 specs, ao lado do `cadastrarEmpresa` que já fazia isso e confere o «Admin» do Início. Reprova fora de
// helpers/empresa.ts: `cadastrarEmpresa(page, empresa, email, { nome })` (`senha` e `titulo` quando o spec precisa de outro). O e-mail de teste sai de `emailUnico(prefixo, info)`.
// A variante que testa o próprio cadastro, ou que o faz de outro jeito, não precisa de marca quando as linhas diferem (ordem trocada, passo a mais ou a menos); quando as 7 linhas são idênticas e o
// spec tem motivo para deixá-las, ponha `// cadastro:ok <motivo>` numa das 3 linhas acima do `goto` (ou na primeira linha do arquivo). O teto nasceu com 84 specs (fatias 2 e 3, TEST-53/54); o TEST-53 tirou 42 e o TEST-54 os outros 42: o cadastro à mão não tem mais teto, só a marca `// cadastro:ok motivo`.
// Limite do TEST-52: só as 7 linhas seguidas e idênticas na forma são pegas; o e-mail e o resto de cada linha podem ser qualquer expressão; a mesma coisa com `getByPlaceholder`, `getByTestId` ou com uma linha de código a mais no meio passa.
// TEST-54: uma única declaração `const|let x = …;` de uma linha entre os preenchimentos (do `goto` à Senha), o caso do `const email = …` no meio, não esconde mais o cadastro: reprova também. Duas declarações em seguida ou outro tipo de linha (`await`, `expect`, `waitForResponse`) no meio ainda passam.
// TEST-59: o TEST-51 só via `enviar(metodo…)` numa linha. Eram mais 21 specs com a mesma função em 7 nomes (`enviar`, `send`, `api`, `call`, `chamar`, `j`, `post`) e 5 formas: o método como primeiro
// parâmetro (`m`, `metodo`, `method`, `verbo`) ou como índice (`request[m](…)`, `api[metodo](…)`), com `request.fetch("/v1" + p, { method })` ou `request[m]("/v1" + p, …)`. Agora `funcaoDeApiLocal(fonte)` lê o arquivo inteiro
// (já sem comentário): acha a declaração `const|let|var X = [async] ( … )` ou `function X(`, com os parâmetros em uma ou em várias linhas, seta com ou sem `async`, e reprova quando o primeiro parâmetro é o método e o corpo
// (as linhas recuadas seguintes, no máximo 10) tem `"/v1"` e `request`/`fetch`, ou quando o corpo despacha por `<objeto>[metodo](`. O **nome não conta**. Pelo nome também (o que o TEST-51 pegava): `enviar|send|api|call|chamar|j` com o método como primeiro parâmetro e `request`/`fetch` no corpo reprova mesmo sem o `/v1` (`fetch(base + p)`), e `enviar(metodo…)` reprova sem corpo. Dentro de helpers/ não reprova (a função interna do `clienteApi`). O dono é `clienteApi.chamar` (helpers/empresa.ts): `apiLogada`/`empresaPorApi`
// para quem entra por login ou cadastro por token, `clienteApi(request, cabecalho, { base })` quando o token já está em mãos, `.resposta(…)` quando o spec lê a resposta crua. O que não dá para trocar fica com `// api:ok motivo` na linha
// da declaração (ou na de cima); o marcador sem motivo não vale. Limites: um `/v1` montado fora das 10 linhas do corpo, o método vindo de uma constante (`const m = "post"`) e a função declarada dentro de texto de várias linhas passam.
// Limite do TEST-51 (agora do TEST-59): o nome não conta e o método pode ser o primeiro parâmetro de qualquer função que fale com `/v1`; `enviar(nome, arquivo)` (sobe um arquivo), `chamar(token)` (devolve um objeto), `aoNorte = (m: number) => …` e `(method === "GET") ? …` passam.
// TEST-56: o resto da API escrita à mão. (1) o cadastro por token (`/v1/auth/cadastro?modo=token`) fora de helpers/ reprova: o dono é `empresaPorApi` (helpers/api-empresa.ts), que cadastra, confirma o e-mail e devolve
// `{ email, cabecalho, get, post, put, chamar }`; a conta que veio da tela é `apiLogada`. (2) `const|let|var get|post|put = [async] (…)` e `function get|post|put(` cujo corpo (a linha da declaração e as 6 seguintes) chama
// `request.` (ou `page.request.`) com `/v1` reprova: é o `get`/`post`/`put` de `clienteApi`, com o método fixo; é o mesmo detector do TEST-59 (`funcaoDeApiLocal(fonte, { metodoFixo: true })`), não outra regex. (3) o roteiro dos
// specs de banco: um `mobile-banco-*.spec.ts` que não importa de `./helpers/banco-api` reprova, e `getByTestId("boleto-config")` / `getByTestId("boleto-salvar-config")` fora de helpers/ (qualquer spec) e `"/financeiro/formas-pagamento"`
// num `mobile-banco-*` reprovam: a conta, a forma «Boleto», o boleto e o Pix dinâmico moram em `prepararContaBancaria`, `prepararBoletoPorApi`, `emitirBoleto…` de helpers/banco-api.ts. O que não dá para trocar (o spec testa o próprio
// cadastro ou o próprio login por token, ou a tela de configuração do boleto) leva `// api:ok motivo` na primeira linha do arquivo, na linha do achado ou até 3 linhas acima (o teto acabou no TEST-58). O marcador sem motivo não vale. (A função com o método como parâmetro, do TEST-59, segue com a janela antiga: só a linha da declaração ou a de cima.)
// Limite do TEST-56: o `boleto-config` só é pego como `getByTestId("…")` (um `locator('[data-testid="boleto-config"]')` passa); o corpo é só a linha da declaração e as 6 seguintes; o `get` que chama `api.get(…)` (outro nome para o `request`), a função com outro nome e o método vindo de uma constante passam; `"/financeiro/formas-pagamento"` só reprova no `mobile-banco-*`
// (nos demais specs é a rota que se consulta); o `/v1/auth/cadastro` sem `?modo=token` (o cadastro por cookie) não conta.
// TEST-58: o teto (scripts/check-specs-helpers.teto.json) foi a zero e o arquivo saiu: nenhuma cópia passa sem a marca `// api:ok motivo` (ou `// cadastro:ok motivo`, no cadastro à mão), na linha do achado, com o motivo.
// TEST-72: `// data:ok motivo` (as 4 regras de data do TEST-42/44) e `// busca:ok motivo` (a busca em folha do TEST-43/46) liberam como `// api:ok`: janela de `marcaEm` (linha, 3 acima ou a primeira do arquivo);
// sem motivo não vale, e a marca que não libera nada é achado («sem uso»). Nenhum spec tem a marca hoje.
// DUP-266: o XML de NF-e dos E2E mora em e2e/tests/helpers/nfe-xml.ts (`xmlNota(emit, emitNome, dest, destNome, numero, { dia, tpAmb, crt, tributacao, item, vICMS })` e `chave(cnpj, numero, dia)`).
// Eram 5 cópias, e a do mobile-contabilidade tinha a chave com o AAMM fixo («2611») que não batia com o `dhEmi`. Reprova fora de helpers/: (a) `function|const chave` e `xmlNota` declarados no spec
// (a conta do dígito verificador e o XML); (b) a linha com `<infNFe` (XML escrito à mão). Precisa de outro campo? Passe a opção ao helper. O XML que não cabe nas opções (compra do fornecedor sem protocolo,
// com vários itens ou com `<cobr>`, lida por `/v1/compras/xml`) leva `// nfe:ok motivo` na linha do achado, na primeira do arquivo ou até 3 acima; a chave desse XML sai de `chave` do helper.
// Limite: só a linha com `<infNFe` é pega; o XML montado por pedaços (`"<inf" + "NFe"`) ou a cópia do helper com outro nome de função passa.
import { readFileSync } from "node:fs";
import { dirname, join, relative } from "node:path";
import { fileURLToPath } from "node:url";
import { arquivosDe, tira } from "./lib/varredor.mjs";

// declaração local: `function`/`async function` dos preparos e `const` das datas (usar o helper importado não conta).
// TEST-28: a anotação de tipo pode conter =>. Só a atribuição inicia a função.
// TEST-30: o regex roda no texto inteiro (sem comentários), então `=\n  async (…) =>` em várias linhas já casa (`\s*` atravessa a quebra); a seta genérica
// (`async <T,>(p: T) =>`, também com `extends`) casa pelo `<…>` opcional antes dos parênteses. Mesmo regex, sem segundo matcher.
const FUNCAO_EMPRESA = /^[ \t]*(?:export\s+)?(?:const|let|var)\s+(entrar|apiLogada|cadastrarEmpresa)\s*(?::(?:[^=;]|=>)+)?=(?!>)\s*(?:async\s*)?(?:function\b|(?:<[^;]*?>\s*(?=\())?(?:\([^)]*\)|[\w$]+)\s*(?::[^=;]+)?=>)/gm;
const DEFINICAO = /^\s*(?:export\s+)?(?:async\s+)?function\*?\s+(cadastrarEmpresa|apiLogada|entrar|escolher|folhaCliente|folhaPag|linhaCat|cartaoRascunho)\b|^\s*(?:export\s+)?(?:const|let|var)\s+(hojeBR|somaDias)\s*=|^\s*(?:export\s+)?(?:const|let|var)\s+(folhaCliente|folhaPag|linhaCat|cartaoRascunho)\s*(?::[^=]+)?=\s*(?:async\s*)?\(/;

// TEST-43: a cabeça da busca em folha escrita à mão (o campo é botão no toque e caixa no computador)
const BUSCA_TOQUE = /getByRole\(\s*[A-Za-z_$][\w$.]*\s*\?\s*["'`]button["'`]\s*:\s*["'`]textbox["'`]/;

// TEST-46: o ternário de dois `getByRole` (button e textbox, nas duas ordens). Procurado na linha e na seguinte (o ramo `:` em outra linha); só vale quando o primeiro `getByRole` está na linha.
const GETBYROLE = String.raw`getByRole\(\s*["'\`]`;
const TERNARIO_BUSCA = new RegExp(String.raw`\?[^?]*?${GETBYROLE}(button|textbox)["'\`][^?]*?\)\s*:\s*[\w$.()]*?${GETBYROLE}(button|textbox)["'\`]`);

// TEST-41: o mesmo localizador do Modo vendedor escrito com outro nome (`const folha = (p: Page) => p.getByRole("dialog", { name: "Para quem é o pedido?" })`)
const LOCALIZADOR_COPIADO = /^\s*(?:export\s+)?(?:const|let|var)\s+([A-Za-z_$][\w$]*)\s*(?::[^=]+)?=\s*(?:async\s*)?\([^)]*\)\s*(?::[^=]+)?=>.*(?:name:\s*["'`](?:Para quem é o pedido\?|Como e quando vai pagar\?)["'`]|getByTestId\(["'`]campo-(?:rascunho|produto)["'`]\)\.filter\()/;

// TEST-51/59: a função de API local com o método como parâmetro (ver `funcaoDeApiLocal`). Só vale fora de helpers/ (onde `clienteApi` a declara).
const NOMES_DO_METODO = new Set(["metodo", "method", "m", "verbo"]);
const DECLARACAO_DE_FUNCAO = /^([ \t]*)(?:export\s+)?(?:(?:const|let|var)\s+([A-Za-z_$][\w$]*)\s*(?::[^=\n]+)?=\s*(?:async\s*)?\(|(?:async\s+)?function\*?\s+([A-Za-z_$][\w$]*)\s*\()/gm;
const DESPACHA_POR_METODO = /[\w$.)\]]\[\s*(?:metodo|method|m|verbo)\s*\]\s*\(/;
// o `/v1` com aspas ou crase antes (`"/v1" + p`), ou depois de `}` (`${base}/v1${p}`) ou de `+`; `/v10` não conta
const CORPO_DE_API = /\/v1(?![\w-])/;
// o que o TEST-51 já pegava pelo nome: a função com esses nomes e o método como primeiro parâmetro reprova sem exigir o `/v1` (o `fetch(base + p)` onde `base` já traz o `/v1`)
const NOMES_CLASSICOS = new Set(["enviar", "send", "api", "call", "chamar", "j"]);
// o primeiro parâmetro é o método: o nome vem seguido de `:` (não `number`), `,`, `)`, `=` ou `?`; `(method === "GET") ? …` e `(m: number)` não são
const PRIMEIRO_PARAMETRO = /^\s*([A-Za-z_$][\w$]*)(\s*\?)?\s*(?:(:)(?!\s*number\b)|,|=(?!=)|$)/;
const FALA_COM_REQUEST = /\b(?:request|fetch)\b/;
const API_OK = /\/\/\s*api:ok\s+\S/;
const MAX_LINHAS_DO_CORPO = 10;
// TEST-56: o `get`/`post`/`put` com o método fixo (o nome é o método) e a mesma conta no corpo: `request.` ou `page.request.` e `/v1`, na declaração e nas 6 linhas seguintes
const METODOS_FIXOS = new Set(["get", "post", "put"]);
const REQUEST_NO_CORPO = /\brequest\s*[.[]/;
const LINHAS_DO_CORPO_FIXO = 6;
// TEST-56: o cadastro por token à mão, o roteiro de banco e as linhas que só o helpers/banco-api.ts escreve
const CADASTRO_POR_TOKEN = /\/v1\/auth\/cadastro\?modo=token/;
const BANCO_SPEC = /(^|[\\/])mobile-banco-[^\\/]*\.spec\.ts$/;
const IMPORTA_BANCO_API = /from\s+["'`]\.\/helpers\/banco-api["'`]/;
const BOLETO_CONFIG = /getByTestId\(\s*["'`](?:boleto-config|boleto-salvar-config)["'`]\s*\)/;
const FORMAS_PAGAMENTO = /["'`]\/financeiro\/formas-pagamento["'`]/;

// TEST-37: linha com e-mail @nitrous.test montado com `Date.now()` e sem o perfil (nem `emailUnico`) na mesma linha
const EMAIL_RELOGIO = /Date\.now\(\)/;
const EMAIL_TESTE = /@nitrous\.test/;
const EMAIL_COM_PERFIL = /project\.name|projeto|perfil|emailUnico/;

// TEST-38: constante (de módulo ou de dentro do describe/teste, em qualquer coluna) que guarda só o relógio. Vale quando o valor tem `Date.now()` e nenhuma
// fonte de unicidade: perfil (`project`, `projeto`, `perfil`), `randomUUID`, `emailUnico` ou `Math.random().toString(36)`. Um `Math.floor(Math.random() * 1000)`
// não conta (1.000 valores). Só vale no spec que roda nos perfis de toque; o filtro é o mesmo de e2e/playwright.config.ts (o teste confere que não divergiu).
const CONSTANTE_RELOGIO = /^\s*(?:export\s+)?(?:const|let|var)\s+([A-Za-z_$][\w$]*)\s*(?::[^=]+)?=.*Date\.now\(\)/;
const COM_UNICIDADE = /project|projeto|perfil|randomUUID|emailUnico|Math\.random\(\)\.toString\(36\)/;
const COM_EMAIL_UNICO = /emailUnico|emailsUnicos/;
export const SPEC_DE_TOQUE = /(^|[\\/])(mobile-[^\\/]*|painel|fiscal-homologacao|acesso-grupos-matriz|acesso-confirmacao|acesso-campos|acesso-sessoes|acesso-aprovacao-link|acesso-limite-aprovacao|acesso-ia-perfil|grupos-ia-cf12|acesso-simulador)\.spec\.ts$/;

// TEST-42: o dia de hoje escrito no spec. (a) dia em UTC: `toISOString()` cortado nos 10 primeiros caracteres; (b) `getFullYear()`, a data pelo fuso do computador; (c) cópia de `dia(n)`.
const DIA_EM_UTC = /toISOString\(\)\s*(?:\.\s*(?:slice|substring|substr)\(\s*0\s*,\s*10\s*\)|\.\s*split\(\s*["'`]T["'`]\s*\)\s*\[\s*0\s*\])/;
const DIA_LOCAL = /\.getFullYear\(\)/;
const DIA_POR_LOCALE = /\.toLocaleDateString\(\s*["'`]sv-SE["'`]/;
const DIA_COPIADO = /^\s*(?:export\s+)?(?:(?:const|let|var)\s+dia\s*(?::[^=]*(?:=>[^=]*)*)?=\s*(?:async\s*)?(?:\([^)]*\)|[A-Za-z_$][\w$]*)\s*(?::[^=]+)?=>|(?:async\s+)?function\*?\s+dia\s*\()/;


// TEST-34: toque de dedo escrito à mão (o texto `Input.dispatchTouchEvent`, em qualquer forma) e `centro(locator)` copiado (função ou arrow de Locator).
const TOQUE = /Input\.dispatchTouchEvent|^\s*(?:export\s+)?(?:async\s+)?function\s+centro\b|^\s*(?:export\s+)?(?:const|let|var)\s+centro\s*=\s*(?:async\s*)?\(\s*\w+\s*:\s*Locator\b/;

// TEST-36: `centro` copiado sem o tipo (o Playwright não checa tipos): `= [async] (<param>[: tipo])[: retorno] =>` e `= [async] <param> =>`.
// `= (await …)` e `= await …` não casam (depois do parêntese ou do nome vem `)`/`:`/`=>`, não um espaço e outra palavra). Quem decide é o corpo (TOQUE_CORPO).
const CENTRO_SETA = /^\s*(?:export\s+)?(?:const|let|var)\s+centro\s*=\s*(?:async\s*)?(?:\(\s*\w+\s*(?::[^)]*)?\)\s*(?::[^=]*)?|\w+\s*)=>(.*)$/;
// o corpo é de toque se, na mesma linha depois da seta ou na linha de baixo, mexe em posição ou em locator
const TOQUE_CORPO = /boundingBox|scrollIntoView|\.locator\b|\.first\s*\(/;

// TEST-52: as 7 linhas do cadastro à mão. O mesmo `P` (page, pg, pagePrep…) em todas; o `getByLabel("E-mail")` aceita `{ exact: true }`.
const CADASTRO_PASSOS = [
  /^await\s+([\w$.]+)\.goto\(\s*["'`]\/cadastro["'`]\s*\);?$/,
  /^await\s+([\w$.]+)\.getByLabel\(\s*["'`]Nome da empresa["'`]\s*\)\.fill\(.+\);?$/,
  /^await\s+([\w$.]+)\.getByLabel\(\s*["'`]Seu nome["'`]\s*\)\.fill\(.+\);?$/,
  /^await\s+([\w$.]+)\.getByLabel\(\s*["'`]E-mail["'`](?:\s*,\s*\{\s*exact:\s*true\s*\})?\s*\)\.fill\(.+\);?$/,
  /^await\s+([\w$.]+)\.getByLabel\(\s*["'`]Senha["'`]\s*\)\.fill\(.+\);?$/,
  /^await\s+criarContaConfirmada\(\s*([\w$.]+)\s*\);?$/,
  /^await\s+fazerDepois\(\s*([\w$.]+)\s*\);?$/,
];
const CADASTRO_OK = /\/\/\s*cadastro:ok\s+\S/;
// TEST-72: as exceções das regras de data (`DIA_*`) e da busca em folha do toque (`BUSCA_TOQUE`, `ternarioDeBusca`); a mesma janela de `marcaEm`
const DATA_OK = /\/\/\s*data:ok\s+\S/;
const BUSCA_OK = /\/\/\s*busca:ok\s+\S/;
// DUP-266: a chave e o XML de NF-e escritos no spec (o dono é helpers/nfe-xml.ts); `// nfe:ok motivo` libera o XML que não cabe nas opções do helper
const NFE_FUNCAO = /^\s*(?:export\s+)?(?:(?:async\s+)?function\*?\s+(chave|xmlNota)\s*\(|(?:const|let|var)\s+(chave|xmlNota)\s*(?::[^=]+)?=\s*(?:async\s*)?(?:\([^)]*\)|[A-Za-z_$][\w$]*)\s*(?::[^=]+)?=>)/;
const NFE_XML_A_MAO = /<infNFe\b/;
const NFE_OK = /\/\/\s*nfe:ok\s+\S/;
const MARCAS_SEM_USO = [
  { ok: DATA_OK, solto: /\/\/\s*data:ok\b/, nome: "`// data:ok` sem uso: a guarda não acha data pelo fuso do computador aqui" },
  { ok: BUSCA_OK, solto: /\/\/\s*busca:ok\b/, nome: "`// busca:ok` sem uso: a guarda não acha busca em folha escrita à mão aqui" },
  { ok: NFE_OK, solto: /\/\/\s*nfe:ok\b/, nome: "`// nfe:ok` sem uso: a guarda não acha XML de NF-e escrito à mão aqui" },
];
const DECLARACAO = /^(?:const|let)\s+[\w$]+\s*(?::[^=]+)?=\s*.+;$/;

// os arquivos donos dos helpers e o dono do toque
export const DONOS = ["e2e/tests/helpers/empresa.ts", "e2e/tests/datas.ts", "e2e/tests/helpers/pedido-passos.ts", "e2e/tests/helpers/campos.ts"];
const DONO_TOQUE = "e2e/tests/helpers/toque.ts";

/** TEST-46: `? getByRole("button"…) : getByRole("textbox"…)` (ou o contrário) na linha, ou com o ramo `:` na seguinte. Os dois papéis têm de ser diferentes. */
function ternarioDeBusca(linha, seguinte) {
  for (const texto of [linha, seguinte === undefined ? null : `${linha} ${seguinte.trim()}`]) {
    const m = texto?.match(TERNARIO_BUSCA);
    if (m && m[1] !== m[2] && m.index < linha.length) return true;
  }
  return false;
}

/** TEST-52: as 7 linhas do cadastro à mão a partir da linha `i` (`goto("/cadastro")`)? Marca `// cadastro:ok motivo` acima do `goto` (3 linhas) ou na primeira linha do arquivo libera. */
function cadastroAMao(linhas, orig, i) {
  const ps = [];
  let j = i;
  for (const [k, re] of CADASTRO_PASSOS.entries()) {
    let m = linhas[j]?.trim().match(re);
    // TEST-54: uma declaração de uma linha entre os preenchimentos (o `const email = …` que o spec escreve no meio) não esconde o cadastro
    if (!m && k >= 1 && k <= 4 && DECLARACAO.test(linhas[j]?.trim() ?? "")) m = linhas[++j]?.trim().match(re);
    if (!m) return false;
    ps.push(m);
    j++;
  }
  if (!ps.every((m) => m[1] === ps[0][1])) return false;
  return marcaEm(orig, i, CADASTRO_OK).length === 0;
}

/** Fecha o `(` da posição `abre` (balanceando `()`, `[]`, `{}`); devolve o índice do `)` ou -1. O texto já vem sem comentário. */
function fechaParenteses(t, abre) {
  let nivel = 0;
  for (let i = abre; i < t.length; i++) {
    const c = t[i];
    if (c === '"' || c === "'" || c === "`") {
      for (i++; i < t.length && t[i] !== c; i++) if (t[i] === "\\") i++;
    } else if (c === "(" || c === "[" || c === "{") nivel++;
    else if (c === ")" || c === "]" || c === "}") {
      nivel--;
      if (nivel === 0) return c === ")" ? i : -1;
    }
  }
  return -1;
}

/**
 * TEST-56/72: as linhas (índices 0-based, sem repetir) com a marca `regex` (`API_OK`, `CADASTRO_OK`, `DATA_OK`, `BUSCA_OK`) que valem para a linha `i`:
 * a primeira do arquivo, a própria `i` ou uma das 3 de cima. Vazio: a linha não está liberada. Quem quer saber se libera usa `.length`.
 */
function marcaEm(orig, i, regex) {
  const janela = new Set([0, i, ...Array.from({ length: Math.min(3, i) }, (_, k) => i - 1 - k)]);
  return [...janela].filter((k) => regex.test(orig[k] ?? ""));
}
const apiOkEm = (orig, i) => marcaEm(orig, i, API_OK).length > 0;

/**
 * TEST-59: funções de API escritas dentro do spec que recebem o método HTTP como parâmetro (ou o usam como índice): [{ nome, linha, trecho }].
 * Lê o arquivo inteiro (sem os comentários); o nome da função não conta. Veja o cabeçalho deste arquivo para o que reprova e para o `// api:ok motivo`.
 * TEST-56: com `metodoFixo`, também reprova a função cujo nome é o método (`get`, `post`, `put`) e que chama `request.` com `/v1` na declaração e nas 6 linhas seguintes.
 */
export function funcaoDeApiLocal(fonte, { metodoFixo = false } = {}) {
  const orig = fonte.split("\n");
  const t = tira(fonte);
  const linhas = t.split("\n");
  const linhaDe = (pos) => t.slice(0, pos).split("\n").length - 1;
  const achados = [];
  DECLARACAO_DE_FUNCAO.lastIndex = 0;
  for (let m = DECLARACAO_DE_FUNCAO.exec(t); m; m = DECLARACAO_DE_FUNCAO.exec(t)) {
    const abre = m.index + m[0].length - 1;
    const fecha = fechaParenteses(t, abre);
    if (fecha < 0) continue;
    const primeiro = t.slice(abre + 1, fecha).match(PRIMEIRO_PARAMETRO)?.[1];
    const recuo = m[1].length;
    const l0 = linhaDe(m.index);
    const lParams = linhaDe(fecha);
    // o corpo: as linhas seguintes mais recuadas que a declaração (ou o fecho `}`/`)`), no máximo 10 depois dos parâmetros
    let lFim = lParams;
    for (let k = lParams + 1; k < linhas.length && k <= lParams + MAX_LINHAS_DO_CORPO; k++) {
      const l = linhas[k];
      if (l.trim() === "" || /^\s*[})\].]/.test(l) || l.search(/\S/) > recuo) lFim = k;
      else break;
    }
    const corpo = linhas.slice(l0, lFim + 1).join("\n");
    const nomeDaFuncao = m[2] ?? m[3];
    const ehMetodo = primeiro && NOMES_DO_METODO.has(primeiro);
    // (a) o método primeiro, `/v1` e request/fetch no corpo; (b) o TEST-51 pelo nome: `enviar(metodo…)` sempre, e os nomes de API com request/fetch sem exigir o `/v1`
    const dePrimeiro = ehMetodo && ((CORPO_DE_API.test(corpo) && FALA_COM_REQUEST.test(corpo)) || (NOMES_CLASSICOS.has(nomeDaFuncao) && (FALA_COM_REQUEST.test(corpo) || (nomeDaFuncao === "enviar" && primeiro === "metodo"))));
    const corpoFixo = linhas.slice(l0, lParams + 1 + LINHAS_DO_CORPO_FIXO).join("\n");
    const fixo = metodoFixo && METODOS_FIXOS.has(nomeDaFuncao) && REQUEST_NO_CORPO.test(corpoFixo) && CORPO_DE_API.test(corpoFixo);
    if (!dePrimeiro && !DESPACHA_POR_METODO.test(corpo) && !fixo) continue;
    // TEST-59 (o método como parâmetro): a marca na linha da declaração ou na de cima; TEST-56 (método fixo): a janela maior de `apiOkEm`
    const soFixo = fixo && !dePrimeiro && !DESPACHA_POR_METODO.test(corpo);
    if (soFixo ? apiOkEm(orig, l0) : API_OK.test(orig[l0]) || (l0 > 0 && API_OK.test(orig[l0 - 1]))) continue;
    const nome = dePrimeiro ? `${nomeDaFuncao}(${primeiro}…) copiado` : DESPACHA_POR_METODO.test(corpo) ? `${nomeDaFuncao}(…[método]…) copiado` : `${nomeDaFuncao}(…) com o método fixo copiado`;
    achados.push({ nome, linha: l0 + 1, trecho: orig[l0].trim().slice(0, 140) });
  }
  return achados;
}

/**
 * Cópias locais dos helpers num arquivo: [{ nome, linha, trecho }]. Comentários não contam.
 * `toque` (padrão true): o spec roda nos perfis de toque; só então a constante de módulo do relógio num e-mail reprova (TEST-38).
 * `emHelpers` (padrão false): o arquivo é de helpers/; aí a função de API com o método como parâmetro não reprova (TEST-51/59: `funcaoDeApiLocal`).
 * `arquivo` (padrão ""): o caminho do spec; só serve à regra dos `mobile-banco-*.spec.ts` (TEST-56).
 */
export function analisar(fonte, { toque = true, emHelpers = false, arquivo = "" } = {}) {
  const orig = fonte.split("\n");
  const achados = [];
  const codigo = tira(fonte);
  const linhas = codigo.split("\n");
  for (const m of codigo.matchAll(FUNCAO_EMPRESA)) {
    const linha = codigo.slice(0, m.index).split("\n").length;
    achados.push({ nome: m[1], linha, trecho: orig[linha - 1].trim().slice(0, 140) });
  }
  const relogios = toque ? linhas.map((l) => (COM_UNICIDADE.test(l) ? null : l.match(CONSTANTE_RELOGIO)?.[1])).filter(Boolean) : [];
  // TEST-72: as linhas de marca que liberaram algum achado (o resto é «sem uso»)
  const usadas = new Set();
  const libera = (i, regex) => {
    const marcas = marcaEm(orig, i, regex);
    marcas.forEach((k) => usadas.add(k));
    return marcas.length > 0;
  };
  const usaRelogioDeModulo = (l) => relogios.some((nome) => new RegExp(`(?<![\\w$.])${nome.replace(/\$/g, "\\$")}(?![\\w$])`).test(l));
  linhas.forEach((l, i) => {
    const m = l.match(DEFINICAO);
    const c = m ? null : l.match(LOCALIZADOR_COPIADO);
    if (m) achados.push({ nome: m[1] ?? m[2] ?? m[3], linha: i + 1, trecho: orig[i].trim().slice(0, 140) });
    else if (c) achados.push({ nome: `${c[1]} (localizador do Modo vendedor copiado)`, linha: i + 1, trecho: orig[i].trim().slice(0, 140) });
    else if (EMAIL_RELOGIO.test(l) && EMAIL_TESTE.test(l) && !EMAIL_COM_PERFIL.test(l)) achados.push({ nome: "e-mail só com o relógio", linha: i + 1, trecho: orig[i].trim().slice(0, 140) });
    else if (EMAIL_TESTE.test(l) && !EMAIL_COM_PERFIL.test(l) && !COM_EMAIL_UNICO.test(l) && usaRelogioDeModulo(l)) achados.push({ nome: "e-mail com o relógio de módulo", linha: i + 1, trecho: orig[i].trim().slice(0, 140) });
    else if (BUSCA_TOQUE.test(l) && !libera(i, BUSCA_OK)) achados.push({ nome: "busca em folha do toque escrita à mão", linha: i + 1, trecho: orig[i].trim().slice(0, 140) });
    else if (ternarioDeBusca(l, linhas[i + 1]) && !libera(i, BUSCA_OK)) achados.push({ nome: "busca em folha do toque escrita à mão (ternário de dois getByRole)", linha: i + 1, trecho: orig[i].trim().slice(0, 140) });
    else if (DIA_COPIADO.test(l) && !libera(i, DATA_OK)) achados.push({ nome: "dia(n) copiado", linha: i + 1, trecho: orig[i].trim().slice(0, 140) });
    else if (DIA_EM_UTC.test(l) && !libera(i, DATA_OK)) achados.push({ nome: "dia de hoje em UTC", linha: i + 1, trecho: orig[i].trim().slice(0, 140) });
    else if (DIA_LOCAL.test(l) && !libera(i, DATA_OK)) achados.push({ nome: "data pelo fuso do computador", linha: i + 1, trecho: orig[i].trim().slice(0, 140) });
    else if (DIA_POR_LOCALE.test(l) && !libera(i, DATA_OK)) achados.push({ nome: "dia de hoje por toLocaleDateString(sv-SE)", linha: i + 1, trecho: orig[i].trim().slice(0, 140) });
    else if (!emHelpers && NFE_FUNCAO.test(l) && !libera(i, NFE_OK)) achados.push({ nome: `${l.match(NFE_FUNCAO)[1] ?? l.match(NFE_FUNCAO)[2]} de NF-e copiada`, linha: i + 1, trecho: orig[i].trim().slice(0, 140) });
    else if (!emHelpers && NFE_XML_A_MAO.test(l) && !libera(i, NFE_OK)) achados.push({ nome: "XML de NF-e escrito à mão", linha: i + 1, trecho: orig[i].trim().slice(0, 140) });
    else if (!emHelpers && cadastroAMao(linhas, orig, i)) achados.push({ nome: "cadastro de empresa escrito à mão (7 linhas)", linha: i + 1, trecho: orig[i].trim().slice(0, 140) });
    else if (!emHelpers && CADASTRO_POR_TOKEN.test(l) && !apiOkEm(orig, i)) achados.push({ nome: "cadastro por token escrito à mão", linha: i + 1, trecho: orig[i].trim().slice(0, 140) });
    else if (!emHelpers && BOLETO_CONFIG.test(l) && !apiOkEm(orig, i)) achados.push({ nome: "configuração do boleto escrita à mão", linha: i + 1, trecho: orig[i].trim().slice(0, 140) });
    else if (!emHelpers && BANCO_SPEC.test(arquivo) && FORMAS_PAGAMENTO.test(l) && !apiOkEm(orig, i)) achados.push({ nome: "forma de pagamento do banco escrita à mão", linha: i + 1, trecho: orig[i].trim().slice(0, 140) });
  });
  // TEST-72: marca com motivo que não liberou nada é achado (como a `//posicional:ok` sem uso)
  for (const { ok, solto, nome } of MARCAS_SEM_USO) orig.forEach((l, k) => { if (solto.test(l) && ok.test(l) && !usadas.has(k)) achados.push({ nome, linha: k + 1, trecho: l.trim().slice(0, 140) }); });
  if (!emHelpers && BANCO_SPEC.test(arquivo) && !IMPORTA_BANCO_API.test(linhas.join("\n")) && !apiOkEm(orig, 0)) achados.push({ nome: "spec de banco sem o roteiro de helpers/banco-api", linha: 1, trecho: orig[0].trim().slice(0, 140) });
  if (!emHelpers) achados.push(...funcaoDeApiLocal(fonte, { metodoFixo: true }));
  return achados.sort((a, b) => a.linha - b.linha);
}

/** Toque de dedo escrito à mão num arquivo (TEST-34): [{ nome, linha, trecho }]. Comentários não contam. Teto zero. */
export function analisarToque(fonte) {
  const orig = fonte.split("\n");
  const achados = [];
  const linhas = tira(fonte).split("\n");
  linhas.forEach((l, i) => {
    const m = l.match(TOQUE);
    const seta = m ? null : l.match(CENTRO_SETA);
    const ehToque = seta && TOQUE_CORPO.test(`${seta[1]}\n${linhas[i + 1] ?? ""}`);
    if (m || ehToque) achados.push({ nome: m && !/centro/.test(m[0]) ? "Input.dispatchTouchEvent" : "centro", linha: i + 1, trecho: orig[i].trim().slice(0, 140) });
  });
  return achados;
}

if (process.argv[1] && fileURLToPath(import.meta.url) === process.argv[1]) {
  const raiz = join(dirname(fileURLToPath(import.meta.url)), "..");
  const erros = [];
  const soltos = {}; // toque escrito fora de helpers/toque.ts: nunca passa
  for (const arq of arquivosDe(join(raiz, "e2e", "tests"))) {
    const rel = relative(raiz, arq);
    if (DONOS.includes(rel)) continue;
    const fonte = readFileSync(arq, "utf8");
    const achados = analisar(fonte, { toque: SPEC_DE_TOQUE.test(rel), emHelpers: rel.startsWith("e2e/tests/helpers/"), arquivo: rel });
    if (achados.length) erros.push(`${rel}: tem ${achados.map((a) => `${a.nome} (linha ${a.linha})`).join(", ")}. Importe de ./helpers/empresa (cadastrarEmpresa — o cadastro de 7 linhas à mão vira cadastrarEmpresa(page, empresa, email, { nome }) —, apiLogada, entrar, emailUnico), de ./helpers/api-empresa (empresaPorApi: o cadastro por token e o get/post/put/chamar da API, no lugar do enviar/api/call local) ou clienteApi(request, cabecalho) de ./helpers/empresa (token já em mãos; .chamar(metodo, p, data, { status }), .resposta(…)), de ./helpers/campos (escolherOpcao, escolherOpcaoToque), de ./helpers/pedido-passos (folhaCliente, folhaPag, linhaCat, cartaoRascunho), de ./helpers/nfe-xml (xmlNota, chave: o XML e a chave da NF-e) ou de ./datas (hoje, somarDias, somarMeses, diaDe: o dia de hoje é o de Brasília, não o UTC nem o do computador, e não se escreve com toLocaleDateString). O que não dá para trocar leva \`// api:ok motivo\` (cadastro por token, get/post/put, boleto-config, formas de pagamento do banco) ou \`// cadastro:ok motivo\` (cadastro à mão), \`// data:ok motivo\` (data fixa que a guarda reprova, como o nascimento com getFullYear()), \`// nfe:ok motivo\` (XML de NF-e que não cabe nas opções do helper) ou \`// busca:ok motivo\` (passo entre o clique e o preenchimento da folha de busca) na linha do achado, na primeira do arquivo ou até 3 acima, com o motivo.`);
    if (rel !== DONO_TOQUE) {
      const toque = analisarToque(fonte);
      if (toque.length) soltos[rel] = toque;
    }
  }
  if (erros.length) {
    console.error("ERRO: cópia de helper ou e-mail sem perfil nos E2E (TEST-27/28/37/38/40/41/42/43/44/46/51/52/56/58/72, DUP-266):");
    for (const e of erros) console.error("ERRO:", e);
    process.exit(1);
  }
  const tocou = Object.entries(soltos).map(([arq, l]) => `${arq}: ${l.map((a) => `${a.nome} (linha ${a.linha})`).join(", ")}. Importe \`centro\`, \`dedo\` ou \`arrastar\` de ./helpers/toque; o toque de dedo só mora lá (teto zero).`);
  if (tocou.length) {
    console.error(["ERRO: toque de dedo escrito de novo no spec (TEST-34):", ...tocou.map((t) => `  - ${t}`)].join("\n"));
    process.exit(1);
  }
  console.log("check-specs-helpers: ok (nenhuma cópia de helper nos specs; sem teto: só passa o que leva `// api:ok motivo`, `// cadastro:ok motivo`, `// data:ok motivo`, `// nfe:ok motivo` ou `// busca:ok motivo`)");
}
