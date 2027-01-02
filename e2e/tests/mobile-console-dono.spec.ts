// api:ok TEST-56: o cadastro por token usa o e-mail fixo por perfil (dono.<perfil>), que o console confere na tela e o arquivo da rodada guarda
import { expect, test } from "@playwright/test";
import { conferirAlturaDeToque, verificaLayout, semRolagemLateral, aplicarTema } from "./helpers/layout";
import { perfil, contextoDoPerfil } from "./helpers/perfil";
import { SENHA, entrar, apiLogada } from "./helpers/empresa";
import { destinatarioFiscal } from "./helpers/destinatario";
import { CNPJ_LOJA, INFO_NFE_SIMPLES, configFiscal } from "./helpers/nfse";
import { respostaProblema } from "./helpers/falhar-rota";
import { CONSOLE, cadastrar, codigoDoDono, conferirLayout, criarDono, digitarCodigo, entrarNoConsole, irPara, descartarPreenchido } from "./helpers/console";
import { apiUrl } from "./api-url";
import { TEMPO } from "./helpers/tempos";
import { destinatarioUnico, emailsPara, textoDoEmail } from "./helpers/mailpit";
import { conexaoWhatsApp } from "./helpers/webhook-whatsapp";
import { assentar } from "./helpers/esperas";
import { abrirContaNoToque, ehCelular } from "./helpers/navegacao";

// CD-00 a CD-20: console do dono (apps/console, outro host). Roda no computador e em todos os perfis de toque (nome `mobile-*`).
// O dono de cada perfil é dono.<perfil>@nitrous.test (a CI local lista os seis em NITROUS_ADMIN_PRODUTO_EMAILS). Tudo de preparo vai pela API
// (fixture `page`); o console é aberto pelo endereço próprio E2E_CONSOLE_URL.
const run = Date.now().toString(36);

/** CNPJ numérico válido e único por chamada (os 12 primeiros dígitos vêm do relógio e do acaso; os dois últimos, do módulo 11). */
function cnpjNovo(): string {
  const base = (Date.now().toString().slice(-8) + String(Math.floor(Math.random() * 1e4)).padStart(4, "0")).split("").map(Number);
  const dv = (d: number[]) => {
    const pesos = d.length === 12 ? [5, 4, 3, 2, 9, 8, 7, 6, 5, 4, 3, 2] : [6, 5, 4, 3, 2, 9, 8, 7, 6, 5, 4, 3, 2];
    const r = d.reduce((a, n, i) => a + n * pesos[i], 0) % 11;
    return r < 2 ? 0 : 11 - r;
  };
  base.push(dv(base));
  base.push(dv(base));
  return base.join("");
}

test.describe("Console do dono", () => {
  test.describe.configure({ mode: "serial" });
  test.setTimeout(TEMPO.fluxoMuitoLongo);

  test("só o dono entra: senha, código de duas etapas, visão geral, telas e tema", async ({ page, request }, info) => {
    const { email, segredo } = await criarDono(page, request, info);

    // quem não é dono não passa da porta (404 da API): «Sem acesso»
    const comum = `comum.${info.project.name}.${run}@nitrous.test`;
    await cadastrar(request, `Comum ${info.project.name} ${run}`, comum);
    await page.goto(CONSOLE + "/");
    await page.getByLabel("E-mail").fill(comum);
    await page.getByLabel("Senha").fill(SENHA);
    await page.getByRole("button", { name: "Continuar" }).click();
    await expect(page.getByRole("heading", { name: "Sem acesso" })).toBeVisible();
    await conferirLayout(page, info, "sem-acesso");

    // senha errada
    await page.goto(CONSOLE + "/");
    await page.getByLabel("E-mail").fill(email);
    await page.getByLabel("Senha").fill("senha-errada-123");
    await page.getByRole("button", { name: "Continuar" }).click();
    await expect(page.getByRole("alert").filter({ hasText: /./ }).first()).toBeVisible();
    await expect(page.getByRole("heading", { name: "Entrar no console" })).toBeVisible();
    await conferirLayout(page, info, "login");

    // código errado, depois o certo
    await page.getByLabel("Senha").fill(SENHA);
    await page.getByLabel("E-mail").fill(email);
    await page.getByRole("button", { name: "Continuar" }).click();
    await digitarCodigo(page, "000000");
    await page.getByRole("button", { name: "Verificar código" }).click();
    await expect(page.getByRole("alert").filter({ hasText: /código|tentativa/i }).first()).toBeVisible();
    await digitarCodigo(page, await codigoDoDono(page, segredo));
    await page.getByRole("button", { name: "Verificar código" }).click();
    await expect(page.getByRole("heading", { level: 1, name: "Visão geral" })).toBeVisible();

    // visão geral: semáforo, indicadores e alertas
    // a visão geral soma todas as empresas da base, que na CI já são centenas: sob carga passa dos 10 s padrão
    await expect(page.getByText("Empresas ativas", { exact: true })).toBeVisible({ timeout: 30_000 });
    await expect(page.getByText("Alertas pendentes").first()).toBeVisible();
    await expect(page.getByRole("img", { name: /Semáforo/ })).toBeVisible();
    await conferirLayout(page, info, "visao-geral");
    // a sessão sobrevive a recarregar a página (cookie de renovação)
    await page.reload();
    await expect(page.getByRole("heading", { level: 1, name: "Visão geral" })).toBeVisible();

    // ROB-45: servidor indisponível na renovação (503) não leva à entrada. O token é recusado (401) e o /auth/refresh responde 503:
    // a tela mostra o aviso de servidor indisponível e a sessão continua; com o servidor de volta, «Tentar novamente» carrega
    const recusa = respostaProblema(401, "Unauthorized", { type: null, detail: null });
    await page.route("**/v1/plataforma/**", (r) => r.fulfill(recusa));
    await page.route("**/v1/auth/refresh", (r) => r.fulfill(respostaProblema(503, "Service Unavailable", { type: null, detail: null, headers: { "Retry-After": "1" } })));
    await irPara(page, /Banco e backups/);
    await expect(page.getByRole("heading", { level: 1, name: "Banco e backups" })).toBeVisible();
    await expect(page.locator(".err-box").getByText(/Servidor indisponível no momento/)).toBeVisible();
    await expect(page.getByRole("heading", { name: "Entrar no console" })).toHaveCount(0);
    await conferirLayout(page, info, "servidor-indisponivel");
    await page.unrouteAll({ behavior: "wait" });
    await page.locator(".err-box").getByRole("button", { name: "Tentar novamente" }).click();
    await expect(page.getByText("Tamanho do banco").first()).toBeVisible();
    await expect(page.getByRole("heading", { name: "Entrar no console" })).toHaveCount(0);

    // ROB-88: o /auth/refresh responde 200 com HTML (portal de rede, proxy): também é «servidor indisponível», não «sessão acabou»
    await page.route("**/v1/plataforma/**", (r) => r.fulfill(recusa));
    await page.route("**/v1/auth/refresh", (r) => r.fulfill({ status: 200, contentType: "text/html", body: "<html><body>Entre na rede do hotel</body></html>" }));
    await irPara(page, /VPS e serviços/);
    await expect(page.getByRole("heading", { level: 1, name: "VPS e serviços" })).toBeVisible();
    await expect(page.locator(".err-box").getByText(/Servidor indisponível no momento/)).toBeVisible();
    await expect(page.getByRole("heading", { name: "Entrar no console" })).toHaveCount(0);
    await page.unrouteAll({ behavior: "wait" });
    await page.locator(".err-box").getByRole("button", { name: "Tentar novamente" }).click();
    await expect(page.getByRole("heading", { level: 1, name: "VPS e serviços" })).toBeVisible();
    await expect(page.getByText(/Servidor indisponível no momento/)).toHaveCount(0);
    await expect(page.getByRole("heading", { name: "Entrar no console" })).toHaveCount(0);

    // ROB-46: servidor fora já na abertura (eu e refresh com 503): a entrada mostra o aviso e «Tentar novamente»; com o servidor de volta,
    // o clique abre a visão geral sem pedir senha (o cookie de sessão continuou)
    const fora = respostaProblema(503, "Service Unavailable", { type: null, detail: null, headers: { "Retry-After": "1" } });
    await page.route("**/v1/plataforma/eu", (r) => r.fulfill(fora));
    await page.route("**/v1/auth/refresh", (r) => r.fulfill(fora));
    await page.goto(CONSOLE + "/");
    await expect(page.getByRole("heading", { name: "Entrar no console" })).toBeVisible();
    await expect(page.getByRole("alert").filter({ hasText: /Servidor indisponível no momento/ })).toBeVisible();
    const tentar = page.getByRole("button", { name: "Tentar novamente" });
    await expect(tentar).toBeVisible();
    await assentar(page); // a tela de entrada sobe 6 px (fadeUp): medir no meio da animação dá 43,99997 de altura
    conferirAlturaDeToque((await tentar.boundingBox())?.height ?? 0);
    await conferirLayout(page, info, "abertura-servidor-indisponivel");
    await page.unrouteAll({ behavior: "wait" });
    await tentar.click();
    await expect(page.getByRole("heading", { level: 1, name: "Visão geral" })).toBeVisible();
    await expect(page.getByRole("heading", { name: "Entrar no console" })).toHaveCount(0);

    // as demais telas abrem e mostram o estado de «não configurado» sem erro
    for (const [nome, titulo, texto] of [
      [/VPS e serviços/, "VPS e serviços", /Leitura da VPS indisponível|CPU/],
      [/Banco e backups/, "Banco e backups", /Tamanho do banco/],
      [/Erros e desempenho/, "Erros e desempenho", /Sentry não configurado|Problemas abertos/],
      [/^Fiscal$/, "Fiscal", /Notas hoje/],
      [/IA e mensagens/, "IA e mensagens", /Custo DeepSeek hoje/],
      [/^WhatsApp$/, "WhatsApp", /Estado do número/], // WA-03
    ] as const) {
      await irPara(page, nome);
      await expect(page.getByRole("heading", { level: 1, name: titulo })).toBeVisible();
      await expect(page.getByText(texto).first()).toBeVisible();
      await expect(page.locator(".err-box")).toHaveCount(0);
      await conferirLayout(page, info, titulo);
    }

    // sair volta para a entrada
    await irPara(page, /^Sair$/);
    await expect(page.getByRole("heading", { name: "Entrar no console" })).toBeVisible();
  });

  // WA-03: o sino do console. A queda do número do WhatsApp (webhook da Evolution) vira aviso não lido; «Marcar todos como lidos» zera o contador,
  // e continua zerado depois de recarregar (a marcação é no servidor, não na tela). Só existe «marcar todos»: não há marcar um aviso só.
  test("sino: a queda do WhatsApp vira aviso não lido e «marcar todos como lidos» zera, inclusive depois de recarregar", async ({ page, request }, info) => {
    const { email, segredo } = await criarDono(page, request, info);
    const API = await apiUrl(request);
    await conexaoWhatsApp(request, API, "open"); // o número já esteve conectado (sem isso, fechar é pareamento e não gera aviso)
    await entrarNoConsole(page, email, segredo);

    const sino = page.getByRole("button", { name: /^Avisos/ });
    const gaveta = page.getByRole("dialog", { name: "Avisos" });
    const marcar = gaveta.getByRole("button", { name: "Marcar todos como lidos" });
    const alvoDeToque = async (b: typeof sino) => {
      if (perfil(info).toque) conferirAlturaDeToque((await b.boundingBox())?.height ?? 0);
    };

    // ponto de partida limpo: os outros perfis deste servidor também deixam avisos
    await sino.click();
    await expect(gaveta).toBeVisible();
    if (await marcar.isVisible()) await marcar.click();
    await expect(marcar).toHaveCount(0);
    await page.keyboard.press("Escape");
    await expect(gaveta).toBeHidden();
    await expect(sino).toHaveAccessibleName("Avisos");

    // a Evolution avisa que o número caiu e voltou: dois avisos novos (a janela de oscilação é 0 na pilha do E2E)
    await conexaoWhatsApp(request, API, "close");
    await conexaoWhatsApp(request, API, "open");
    await page.reload();
    await expect(page.getByRole("heading", { level: 1, name: "Visão geral" })).toBeVisible();
    await expect(sino).toHaveAccessibleName("Avisos: 2 não lidos"); // o selo aparece antes de abrir o sino
    await expect(sino.locator(".ct")).toHaveText("2");
    await alvoDeToque(sino);
    await conferirLayout(page, info, "sino-com-avisos");

    // a gaveta lista os dois, o mais recente primeiro; ao abrir nada é marcado sozinho
    await sino.click();
    await expect(gaveta).toBeVisible();
    const itens = gaveta.getByRole("listitem"); // inclui os avisos antigos, já lidos, de outros perfis: confere só os dois mais recentes
    await expect(itens.nth(1)).toBeVisible();
    const total = await itens.count();
    await expect(itens.nth(0)).toContainText("WhatsApp da plataforma reconectado");
    await expect(itens.nth(1)).toContainText("WhatsApp da plataforma desconectado");
    await expect(sino).toHaveAccessibleName("Avisos: 2 não lidos");
    await alvoDeToque(marcar);
    await conferirLayout(page, info, "sino-gaveta");

    // marcar todos como lidos: o botão e o selo somem; os avisos continuam na lista (esmaecidos)
    await marcar.click();
    await expect(marcar).toHaveCount(0);
    await expect(sino).toHaveAccessibleName("Avisos");
    await expect(sino.locator(".ct")).toHaveCount(0);
    await expect(itens).toHaveCount(total);
    await page.keyboard.press("Escape");
    await expect(gaveta).toBeHidden();

    // depois de recarregar continua tudo lido
    await page.reload();
    await expect(page.getByRole("heading", { level: 1, name: "Visão geral" })).toBeVisible();
    await expect(sino).toHaveAccessibleName("Avisos");
    await sino.click();
    await expect(gaveta).toBeVisible();
    await expect(itens).toHaveCount(total);
    await expect(itens.nth(0)).toContainText("WhatsApp da plataforma reconectado");
    await expect(marcar).toHaveCount(0);
    await expect(sino).toHaveAccessibleName("Avisos");
  });

  test("empresas: busca, ficha, suspender com motivo (o acesso cai na hora), reativar e auditoria", async ({ page, request }, info) => {
    const { email, segredo } = await criarDono(page, request, info);
    const API = await apiUrl(request);
    const nome = `Padaria Console ${info.project.name} ${run}`;
    const emailEmpresa = `padaria.${info.project.name}.${run}@nitrous.test`;
    const tokenEmpresa = await cadastrar(request, nome, emailEmpresa);
    await entrarNoConsole(page, email, segredo);

    await irPara(page, /^Empresas$/);
    await expect(page.getByRole("heading", { level: 1, name: "Empresas" })).toBeVisible();
    await page.getByRole("searchbox", { name: "Buscar empresa" }).fill(`Padaria Console ${info.project.name} ${run}`);
    const linha = page.getByRole("row", { name: new RegExp(`Abrir ${nome}`) });
    await expect(linha).toBeVisible();
    await conferirLayout(page, info, "empresas");

    // busca sem resultado: estado vazio com «Limpar filtros»
    // a busca é adiada em 300 ms e só então vai à API: espera a resposta desta busca (a lista sem filtro já estava na tela)
    const buscaVazia = page.waitForResponse((r) => r.url().includes("/plataforma/empresas") && r.url().includes("zzz-nao-existe-"));
    await page.getByRole("searchbox", { name: "Buscar empresa" }).fill("zzz-nao-existe-" + run);
    expect((await buscaVazia).ok()).toBeTruthy();
    await expect(page.getByText("Nenhuma empresa com esses filtros")).toBeVisible();
    await page.getByRole("button", { name: "Limpar filtros" }).click();
    await page.getByRole("searchbox", { name: "Buscar empresa" }).fill(`Padaria Console ${info.project.name} ${run}`);

    // ficha com linha do tempo
    await linha.click();
    const ficha = page.getByRole("dialog", { name: new RegExp(nome) });
    await expect(ficha).toBeVisible();
    await expect(ficha.getByText("Linha do tempo")).toBeVisible();
    await expect(ficha.getByText(emailEmpresa)).toBeVisible();
    await conferirLayout(page, info, "ficha");

    // suspender: o motivo é obrigatório
    await ficha.getByRole("button", { name: "Suspender" }).click();
    const modal = page.getByRole("dialog", { name: "Suspender empresa" });
    await expect(modal).toBeVisible();
    await modal.getByRole("button", { name: "Suspender" }).click();
    await expect(modal.getByText(/pelo menos 10 caracteres/)).toBeVisible();
    await modal.getByLabel(/Motivo/).fill("inadimplência de três meses seguidos");
    await modal.getByRole("button", { name: "Suspender" }).click();
    await expect(page.getByText("Empresa suspensa", { exact: true })).toBeVisible();
    await expect(ficha.getByRole("button", { name: "Reativar" })).toBeVisible();

    // o acesso da empresa caiu: a sessão aberta e o login novo
    const me = await request.get(API + "/v1/auth/me", { headers: { Authorization: `Bearer ${tokenEmpresa}` } });
    expect(me.status()).toBe(401);
    const login = await request.post(API + "/v1/auth/login?modo=token", { data: { email: emailEmpresa, senha: SENHA } });
    expect(login.status()).toBe(401);
    expect(await login.text()).toContain("suspenso");

    // reativar
    await ficha.getByRole("button", { name: "Reativar" }).click();
    const modal2 = page.getByRole("dialog", { name: "Reativar empresa" });
    await modal2.getByLabel(/Motivo/).fill("regularizou o pagamento hoje cedo");
    await modal2.getByRole("button", { name: "Reativar" }).click();
    await expect(ficha.getByRole("button", { name: "Suspender" })).toBeVisible();
    const volta = await request.post(API + "/v1/auth/login?modo=token", { data: { email: emailEmpresa, senha: SENHA } });
    expect(volta.status()).toBe(200);

    // estender o teste (empresa nova está em teste)
    await ficha.getByRole("button", { name: "Estender teste" }).click();
    const modal3 = page.getByRole("dialog", { name: "Estender o período de teste" });
    await modal3.getByLabel("Dias adicionais").selectOption("14");
    await modal3.getByLabel(/Motivo/).fill("pediu mais duas semanas para importar");
    await modal3.getByRole("button", { name: "Estender" }).click();
    await expect(page.getByText("Teste estendido", { exact: true })).toBeVisible();
    await conferirLayout(page, info, "ficha-depois");

    // fecha com Esc e devolve o foco à linha
    await page.keyboard.press("Escape");
    await expect(ficha).toBeHidden();

    // a auditoria mostra tudo o que foi feito
    await irPara(page, /Registro de auditoria/);
    await expect(page.getByRole("heading", { level: 1, name: "Registro de auditoria" })).toBeVisible();
    for (const t of ["Empresa suspensa", "Empresa reativada", "Teste estendido", "Entrada no console"]) await expect(page.getByText(t, { exact: true }).first()).toBeVisible();
    await expect(page.getByText("inadimplência de três meses seguidos").first()).toBeVisible();
    await conferirLayout(page, info, "auditoria");
  });

  test("fase 2 (negócio): telas, custos, resposta de suporte por e-mail e aviso na faixa do ERP", async ({ page, request, browser }, info) => {
    const { email, segredo } = await criarDono(page, request, info);
    const API = await apiUrl(request);
    const empresa = `Suporte Console ${info.project.name} ${run}`;
    const emailEmpresa = `suporte.${info.project.name}.${run}@nitrous.test`;
    const token = await cadastrar(request, empresa, emailEmpresa);
    const h = { Authorization: `Bearer ${token}` };
    // a empresa reporta um problema (o que «Reportar problema» faz além do Sentry)
    const assunto = `Cupom não imprime ${info.project.name} ${run}`;
    const rel = await request.post(API + "/v1/suporte/chamados", { headers: h, data: { mensagem: assunto + "\nJá tentei duas vezes.", origem_id: `e2e${run}${info.project.name}`.replace(/\W/g, "").slice(0, 40) } });
    expect(rel.status(), await rel.text()).toBe(201);
    await entrarNoConsole(page, email, segredo);

    // as telas novas abrem sem erro e sem rolagem lateral
    for (const [nome, titulo, texto] of [
      [/Funil de cadastro/, "Funil de cadastro", /Cadastros no período/],
      [/Uso do produto/, "Uso do produto", /Usuários ativos hoje/],
      [/Custos e margem/, "Custos e margem", /Custo mensal da plataforma/],
      [/^Segurança$/, "Segurança", /Avisos de senha incorreta/],
      [/^Integrações$/, "Integrações", /Tokens vencendo/],
    ] as const) {
      await irPara(page, nome);
      await expect(page.getByRole("heading", { level: 1, name: titulo })).toBeVisible();
      await expect(page.getByText(texto).first()).toBeVisible();
      await expect(page.locator(".err-box")).toHaveCount(0);
      await conferirLayout(page, info, titulo);
    }

    // custos: informar, com motivo
    await irPara(page, /Custos e margem/);
    await page.getByRole("button", { name: "Informar custos" }).click();
    const editor = page.getByRole("dialog", { name: "Informar custos" });
    await expect(editor).toBeVisible();
    await editor.getByLabel("VPS", { exact: true }).fill("189");
    // CON-69C: a cotação aceita ponto e vírgula, digitada tecla a tecla
    const cotacao = editor.getByLabel("Dólar em reais (para a IA)");
    await cotacao.fill("");
    await cotacao.pressSequentially("5.4");
    await expect(cotacao).toHaveValue("5.4");
    await editor.getByRole("button", { name: "Salvar custos" }).click();
    await expect(editor.getByText(/pelo menos 10 caracteres/)).toBeVisible();
    await editor.getByLabel(/Motivo/).fill("valores da fatura de dezembro");
    // SAAS-01B: só o preço alterado vai ao servidor; uma tela antiga não desfaz o preço gravado no catálogo
    const gravacao = page.waitForRequest((r) => r.method() === "PUT" && r.url().endsWith("/v1/plataforma/custos"));
    await editor.getByRole("button", { name: "Salvar custos" }).click();
    const enviado = (await gravacao).postDataJSON();
    expect(enviado).toMatchObject({ versao: expect.any(String), config: { usd_brl: 5.4 } });
    // só o preço alterado vai ao servidor (`toMatchObject` aceitaria qualquer conteúdo num objeto vazio esperado)
    expect(enviado.config.planos_brl).toEqual({});
    await expect(page.getByText("Custos salvos", { exact: true })).toBeVisible();
    await expect(page.getByText("R$ 189,00").first()).toBeVisible();
    await conferirLayout(page, info, "custos-depois");

    // CON-69C: separador de milhares ambíguo é recusado, nunca gravado como outro valor
    await page.getByRole("button", { name: "Informar custos" }).click();
    const vps = editor.getByLabel("VPS", { exact: true });
    await editor.getByLabel(/Motivo/).fill("conferência dos separadores");
    for (const valor of ["1,234.56", "1.200"]) {
      await vps.fill(valor);
      await editor.getByRole("button", { name: "Salvar custos" }).click();
      await expect(editor.getByRole("alert")).toContainText("Confira os valores marcados");
      await expect(vps).toHaveAttribute("aria-invalid", "true");
    }
    // o descarte apaga também o motivo
    await editor.getByRole("button", { name: "Cancelar" }).click();
    await descartarPreenchido(editor);
    await page.getByRole("button", { name: "Informar custos" }).click();
    await expect(editor.getByLabel(/Motivo/)).toHaveValue("");

    // 409: o digitado continua, o que mudou aparece e «Salvar» grava sobre a versão atual. A versão antiga vai na primeira
    // gravação (o servidor responde 409 de verdade) e a leitura seguinte traz o espaço alterado «em outra janela».
    let antiga = true;
    await page.route("**/v1/plataforma/custos", async (r) => {
      if (r.request().method() === "PUT" && antiga) return r.continue({ postData: JSON.stringify({ ...r.request().postDataJSON(), versao: "2001-01-01T00:00:00Z" }) });
      if (r.request().method() !== "GET" || !antiga) return r.continue();
      const resposta = await r.fetch();
      const corpo = await resposta.json();
      return r.fulfill({ response: resposta, json: { ...corpo, config: { ...corpo.config, gb_brl: 7 } } });
    });
    await vps.fill("1.234,56");
    await editor.getByLabel(/Motivo/).fill("gravação sobre a versão atual");
    await editor.getByRole("button", { name: "Salvar custos" }).click();
    await expect(editor.getByRole("alert")).toContainText("alterados em outra janela");
    await expect(editor.getByRole("list", { name: "Valores alterados em outra janela" })).toContainText("Espaço: R$ por GB por mês");
    await expect(vps).toHaveValue("1.234,56");
    await expect(editor.getByLabel("Espaço: R$ por GB por mês")).toHaveValue("7");
    antiga = false;
    const regravacao = page.waitForRequest((r) => r.method() === "PUT" && r.url().endsWith("/v1/plataforma/custos"));
    await editor.getByRole("button", { name: "Salvar custos" }).click();
    expect((await regravacao).postDataJSON().config).toMatchObject({ gb_brl: 7, fixos: expect.arrayContaining([expect.objectContaining({ chave: "vps", brl: 1234.56 })]) });
    await expect(editor).toBeHidden();
    await page.unroute("**/v1/plataforma/custos");

    // suporte: abrir o chamado e responder
    await irPara(page, /Suporte e avisos/);
    await expect(page.getByRole("heading", { level: 1, name: "Suporte e avisos" })).toBeVisible();
    await expect(page.getByText(assunto)).toBeVisible();
    await conferirLayout(page, info, "suporte");
    await page.locator("li", { hasText: assunto }).getByRole("button", { name: /Abrir chamado/ }).click();
    const conversa = page.getByRole("dialog", { name: new RegExp(assunto) });
    await expect(conversa.getByText("Já tentei duas vezes.")).toBeVisible();
    await conversa.getByLabel(/Resposta/).fill("Reinicie a impressora e tente de novo, por favor.");
    await conversa.getByRole("button", { name: "Responder", exact: true }).click();
    await expect(page.getByText("Resposta enviada por e-mail", { exact: true })).toBeVisible();
    await expect(conversa.getByText("Reinicie a impressora")).toBeVisible();
    // depois de responder o foco pode ter saído da gaveta (o botão some do ar): fecha pelo botão, que não depende do foco
    await conversa.getByRole("button", { name: "Fechar" }).click();
    await expect(conversa).toBeHidden();
    // a empresa recebeu a resposta
    const meus = await request.get(API + "/v1/suporte/chamados", { headers: h });
    expect(JSON.stringify(await meus.json())).toContain("Reinicie a impressora");

    // aviso para todas as empresas
    const titulo = `Manutenção ${info.project.name} ${run}`;
    await page.getByRole("button", { name: "Novo aviso" }).click();
    const aviso = page.getByRole("dialog", { name: "Novo aviso" });
    await aviso.getByLabel("Título", { exact: true }).fill(titulo);
    await aviso.getByLabel("Texto", { exact: true }).fill("O sistema fica fora do ar das 02h às 03h.");
    await aviso.getByLabel("Tipo").selectOption("manutencao");
    // o aviso vale para TODAS as empresas e a suíte roda em paralelo: dura só 15 min e é encerrado ao fim do teste
    await aviso.getByLabel("Término", { exact: true }).fill(await page.evaluate(() => new Date(Date.now() + 15 * 60_000 - new Date().getTimezoneOffset() * 60_000).toISOString().slice(0, 16)));
    await aviso.getByRole("button", { name: "Publicar aviso" }).click();
    await expect(aviso.getByText(/Preencha título/)).toBeVisible();
    await aviso.getByLabel(/Motivo/).fill("janela de manutenção do banco");
    await aviso.getByRole("button", { name: "Publicar aviso" }).click();
    await expect(page.getByText("Aviso publicado", { exact: true })).toBeVisible();
    await expect(page.getByText(titulo).first()).toBeVisible();

    // a auditoria registra a leitura das telas com dados por empresa e as ações
    await irPara(page, /Registro de auditoria/);
    for (const t of ["Custos informados", "Chamado respondido", "Aviso publicado", "Tela aberta"]) await expect(page.getByText(t, { exact: true }).first()).toBeVisible();

    // no ERP da empresa a faixa aparece e pode ser dispensada. Contexto próprio: o cookie de sessão do console (mesmo host, outra porta)
    // já deixaria `page` logada no ERP como o dono, e o aviso, global, ficaria visível para os outros testes até vencer
    const erp = await contextoDoPerfil(browser, info);
    try {
      const p2 = await erp.newPage();
      await entrar(p2, emailEmpresa, { exato: true, aguardarSaida: true });
      const faixa = p2.getByRole("region", { name: "Avisos da plataforma" });
      await expect(faixa.getByText(titulo)).toBeVisible();
      if (perfil(info).toque) await verificaLayout(p2, { navegacao: ".top .icon-btn", conteudo: ".page" });
      await faixa.getByRole("button", { name: /Dispensar aviso/ }).click();
      await expect(faixa).toBeHidden();
    } finally {
      await erp.close();
      // encerra o aviso pelo console (também quando o ERP falhou): nenhum outro teste vê a faixa
      await irPara(page, /Suporte e avisos/);
      const linha = page.getByRole("listitem").filter({ hasText: titulo });
      await linha.getByRole("button", { name: "Encerrar" }).click();
      await linha.getByLabel("Motivo para encerrar").fill("fim do teste automatizado");
      await linha.getByRole("button", { name: "Confirmar" }).click();
      await expect(page.getByText("Aviso encerrado", { exact: true })).toBeVisible();
    }
  });

  test("fase 3 (operação): filas, recurso em teste por empresa, resumo e alertas, pedido de LGPD e auditoria", async ({ page, request }, info) => {
    const { email, segredo } = await criarDono(page, request, info);
    const API = await apiUrl(request);
    const empresa = `Operacao Console ${info.project.name} ${run}`;
    const token = await cadastrar(request, empresa, `operacao.${info.project.name}.${run}@nitrous.test`);
    const h = { Authorization: `Bearer ${token}` };
    await entrarNoConsole(page, email, segredo);

    // as telas novas abrem sem erro e sem rolagem lateral
    for (const [nome, titulo, texto] of [
      [/Filas e tarefas/, "Filas e tarefas", /Coletor de métricas da VPS/],
      [/Recursos em teste/, "Recursos em teste", /Um recurso novo é criado desativado/],
      [/Alertas e resumo diário/, "Alertas e resumo diário", /Alertas enviados/],
      [/LGPD e dados/, "LGPD e dados", /Pedidos das empresas/],
    ] as const) {
      await irPara(page, nome);
      await expect(page.getByRole("heading", { level: 1, name: titulo })).toBeVisible();
      await expect(page.getByText(texto).first()).toBeVisible();
      await expect(page.locator(".err-box")).toHaveCount(0);
      await conferirLayout(page, info, titulo);
    }

    // recursos em teste: criar para uma empresa só, a empresa passa a enxergar a chave; desligar tira na hora
    const chave = `e2e-${info.project.name.replace(/^mobile-/, "").slice(0, 10)}-${run}`;
    await irPara(page, /Recursos em teste/);
    await page.getByRole("button", { name: "Novo recurso" }).click();
    const rec = page.getByRole("dialog", { name: "Novo recurso" });
    await rec.getByLabel(/^Chave/).fill(chave);
    await rec.getByLabel("Nome", { exact: true }).fill(`Recurso de teste ${run}`);
    await rec.getByLabel("Abrangência").selectOption("algumas");
    await rec.getByRole("searchbox", { name: "Buscar empresa para o recurso" }).fill(empresa);
    await rec.getByRole("checkbox", { name: empresa }).check();
    await rec.getByRole("button", { name: "Salvar recurso" }).click();
    await expect(rec.getByText(/pelo menos 10 caracteres/)).toBeVisible();
    await rec.getByLabel(/Motivo/).fill("liberar o recurso só para a empresa piloto");
    await rec.getByRole("button", { name: "Salvar recurso" }).click();
    await expect(page.getByText("Recurso salvo", { exact: true })).toBeVisible();
    await expect(page.getByText(chave, { exact: true })).toBeVisible();
    await conferirLayout(page, info, "recursos-depois");
    const ligados = async () => ((await (await request.get(API + "/v1/recursos-plataforma", { headers: h })).json()).ligados as string[]);
    expect(await ligados()).toContain(chave);
    await page.getByRole("button", { name: `Alterar Recurso de teste ${run}` }).click();
    const alt = page.getByRole("dialog", { name: /^Alterar/ });
    await alt.getByLabel("Abrangência").selectOption("desligado");
    await alt.getByLabel(/Motivo/).fill("encerrar o piloto do recurso de teste");
    await alt.getByRole("button", { name: "Salvar recurso" }).click();
    await expect(alt).toBeHidden(); // o aviso «Recurso salvo» da criação ainda pode estar na tela: a gravação acaba quando o diálogo fecha
    await expect(page.getByText("Recurso salvo", { exact: true }).first()).toBeVisible();
    await expect.poll(ligados).not.toContain(chave);

    // resumo e alertas: ligar com motivo e desligar de novo (não deixa o resumo diário ligado no ambiente de teste)
    await irPara(page, /Alertas e resumo diário/);
    for (const ligar of [true, false]) {
      const caixa = page.getByRole("checkbox", { name: /Enviar o resumo diariamente/ });
      await (ligar ? caixa.check() : caixa.uncheck());
      await page.getByRole("button", { name: "Salvar configuração" }).click();
      const m = page.getByRole("dialog", { name: "Salvar configuração" });
      await m.getByRole("button", { name: "Salvar", exact: true }).click();
      await expect(m.getByText(/pelo menos 10 caracteres/)).toBeVisible();
      await m.getByLabel(/Motivo/).fill(ligar ? "ligar o resumo diário para conferir" : "desligar de novo depois da conferência");
      await m.getByRole("button", { name: "Salvar", exact: true }).click();
      await expect(page.getByText("Configuração salva", { exact: true })).toBeVisible();
      await expect(page.getByText(ligar ? "Ativado" : "Desativado", { exact: true }).first()).toBeVisible();
    }
    await conferirLayout(page, info, "resumo-depois");

    // LGPD: registrar o pedido de exclusão e concluir
    await irPara(page, /LGPD e dados/);
    await page.getByRole("button", { name: "Registrar pedido" }).click();
    const ped = page.getByRole("dialog", { name: "Registrar pedido de LGPD" });
    await ped.getByRole("searchbox", { name: "Buscar empresa" }).fill(empresa);
    await expect(ped.getByRole("option", { name: empresa })).toBeAttached();
    await ped.getByRole("combobox", { name: "Empresa", exact: true }).selectOption({ label: empresa }); // o <label> envolve o select: o texto dele inclui as opções
    await ped.getByLabel("Tipo").selectOption("exclusao");
    await ped.getByLabel(/^Solicitante/).fill("Administradora da empresa");
    await ped.getByRole("button", { name: "Registrar pedido" }).click();
    await expect(ped.getByText(/pelo menos 10 caracteres/)).toBeVisible();
    await ped.getByLabel(/Motivo/).fill("pedido recebido por e-mail em 01/12");
    await ped.getByRole("button", { name: "Registrar pedido" }).click();
    await expect(page.getByText("Pedido registrado", { exact: true })).toBeVisible();
    const linha = page.locator("li", { hasText: `Exclusão de dados · ${empresa}` });
    await expect(linha).toBeVisible();
    await expect(page.getByText("Pedido de LGPD registrado", { exact: true }).first()).toBeVisible();
    await conferirLayout(page, info, "lgpd-depois");
    await linha.getByRole("button", { name: `Concluir pedido de ${empresa}` }).click();
    const fim = page.getByRole("dialog", { name: "Concluir pedido" });
    await fim.getByLabel(/Motivo/).fill("dados tratados e confirmados com a empresa");
    await fim.getByRole("button", { name: "Concluir pedido" }).click();
    await expect(page.getByText("Pedido atualizado", { exact: true })).toBeVisible();
    await expect(linha.getByText("Concluído", { exact: true })).toBeVisible();

    // a auditoria registra as ações novas
    await irPara(page, /Registro de auditoria/);
    for (const t of ["Recurso em teste alterado", "Alertas e resumo diário configurados", "Pedido de LGPD registrado", "Pedido de LGPD atualizado"]) await expect(page.getByText(t, { exact: true }).first()).toBeVisible();
  });

  // EMP-04: o dono salva os dias de teste (o mesmo valor: o padrão das empresas novas não muda), muda o plano de uma empresa pelo console
  // (auditado) e a empresa vê o plano novo e os limites. A contagem real do teste é do teste Go; aqui a faixa e a página usam /conta/plano simulado.
  test("planos: dias de teste, mudar o plano de uma empresa, faixa de aviso e página Plano", async ({ page, request, browser }, info) => {
    const { email, segredo } = await criarDono(page, request, info);
    const nome = `Plano E2E ${info.project.name} ${run}`;
    const emailEmpresa = `plano.${info.project.name}.${run}@nitrous.test`;
    await cadastrar(request, nome, emailEmpresa);
    await entrarNoConsole(page, email, segredo);

    await irPara(page, /^Planos$/);
    await expect(page.getByRole("heading", { level: 1, name: "Planos" })).toBeVisible();
    for (const p of ["Essencial", "Pro", "Plus"]) await expect(page.getByRole("row", { name: new RegExp(p) }).first()).toBeVisible();
    await conferirLayout(page, info, "planos");

    // dias de teste: salva o valor que já está (não muda o padrão global) e confere o registro de auditoria
    const dias = ((await page.getByTestId("teste-dias").innerText()).match(/\d+/) ?? ["14"])[0];
    await page.getByRole("button", { name: "Alterar", exact: true }).click();
    const diasModal = page.getByRole("dialog", { name: "Dias de teste" });
    await diasModal.getByLabel("Dias").fill(dias);
    await diasModal.getByLabel(/Motivo/).fill("conferência do E2E: mesmo valor de antes");
    // CON-69C: a primeira gravação leva uma versão antiga; o digitado continua e «Salvar» outra vez grava
    let antiga = true;
    await page.route("**/v1/plataforma/teste-dias", (r) => {
      const enviar = antiga ? { postData: JSON.stringify({ ...r.request().postDataJSON(), versao: "2001-01-01T00:00:00Z" }) } : {};
      antiga = false;
      return r.continue(enviar);
    });
    await diasModal.getByRole("button", { name: "Salvar" }).click();
    await expect(diasModal.getByText(/Alterado em outra janela/)).toBeVisible();
    await expect(diasModal.getByLabel("Dias")).toHaveValue(dias);
    await diasModal.getByRole("button", { name: "Salvar" }).click();
    await expect(page.getByText("Dias de teste salvos", { exact: true })).toBeVisible();
    await expect(page.getByTestId("teste-dias")).toContainText(dias);

    // mudar o plano da empresa pelo console
    await irPara(page, /^Empresas$/);
    await page.getByRole("searchbox", { name: "Buscar empresa" }).fill(nome);
    await page.getByRole("row", { name: new RegExp(`Abrir ${nome}`) }).click();
    const ficha = page.getByRole("dialog", { name: new RegExp(nome) });
    await ficha.getByRole("button", { name: "Alterar plano" }).click();
    const modal = page.getByRole("dialog", { name: "Alterar o plano" });
    await modal.getByLabel("Novo plano").selectOption({ label: "Pro" });
    await modal.getByLabel(/Motivo/).fill("contratou o plano Pro por telefone");
    await modal.getByRole("button", { name: "Alterar plano" }).click();
    await expect(page.getByText("Plano alterado", { exact: true })).toBeVisible();
    await expect(ficha.getByText("Pro", { exact: true }).first()).toBeVisible();
    await page.keyboard.press("Escape");
    await irPara(page, /Registro de auditoria/);
    await expect(page.getByText("Dias de teste alterados", { exact: true }).first()).toBeVisible();
    await expect(page.getByText("Plano alterado", { exact: true }).first()).toBeVisible();

    // a empresa entra: a página mostra o plano real (Pro, limite de 10 usuários); a faixa vem do /conta/plano simulado a 5 dias do fim.
    // Contexto próprio: o cookie de sessão do console (mesmo host, outra porta) já deixaria `page` logada no ERP como o dono
    const erp = await contextoDoPerfil(browser, info);
    try {
      const p2 = await erp.newPage();
      await p2.route("**/v1/conta/plano", async (route) => {
        const real = await (await route.fetch()).json();
        await route.fulfill({ json: { ...real, situacao: "teste", dias_restantes: 5, avisar_teste: true, teste_vencido: false, somente_leitura: false } });
      });
      await entrar(p2, emailEmpresa, { exato: true, aguardarSaida: true });
      const faixa = p2.getByTestId("aviso-plano");
      await expect(faixa).toContainText("O período de teste termina em 5 dias");
      await faixa.getByRole("link", { name: "Ver plano" }).click();
      await expect(p2.getByRole("heading", { level: 1, name: "Plano e período de teste" })).toBeVisible();
      await expect(p2.getByTestId("plano-nome")).toHaveText("Pro");
      await expect(p2.getByText("de 10")).toBeVisible();
      await expect(p2.getByTestId("plano-teste-ate")).toContainText("faltam 5 dias");
      for (const tema of ["light", "dark"]) {
        await aplicarTema(p2, tema);
        // alvos de 44 px só valem no toque; no computador confere que a tela não estoura na horizontal
        if (perfil(info).toque) await verificaLayout(p2, { conteudo: ".plano-pagina, .aviso-plano" });
        else await semRolagemLateral(p2, { mensagem: `Plano (${tema}): rolagem horizontal da página` });
      }
    } finally {
      await erp.close();
    }
  });

  // EMP-03: o dono cria uma empresa pelo console. O administrador recebe o convite por e-mail (Mailpit), define a senha e entra.
  test("nova empresa: consulta do CNPJ, validações, criação com convite, auditoria e CNPJ repetido", async ({ page, request }, info) => {
    const { email, segredo } = await criarDono(page, request, info);
    const cnpj = cnpjNovo();
    const emailAdmin = destinatarioUnico("novaemp");
    const API = await apiUrl(request);
    await page.route("**/v1/consultas/cnpj/*", (route) => route.fulfill({ json: {
      cnpj, razao_social: `MERCEARIA CONSOLE ${info.project.name} ${run}`.toUpperCase(), nome_fantasia: "Mercearia Console", situacao: "ATIVA", email: "", telefone: "",
      endereco: { cep: "44001000", logradouro: "RUA DAS FLORES", numero: "120", complemento: "", bairro: "CENTRO", cidade: "Feira de Santana", uf: "BA", codigo_ibge: "2910800" } } }));
    await entrarNoConsole(page, email, segredo);
    await irPara(page, /^Empresas$/);

    await page.getByRole("button", { name: "Nova empresa" }).click();
    const modal = page.getByRole("dialog", { name: "Nova empresa" });
    await expect(modal).toBeVisible();
    await conferirLayout(page, info, "nova-empresa");

    // criar sem preencher: as mensagens aparecem junto dos campos e nada é enviado
    await modal.getByRole("button", { name: "Revisar e criar" }).click();
    await expect(modal.getByText("Informe a razão social.")).toBeVisible();
    await expect(modal.getByText("Informe um e-mail válido.")).toBeVisible();
    await expect(modal.getByText("Informe o motivo com pelo menos 10 caracteres.")).toBeVisible();

    // consulta do CNPJ preenche razão social e endereço
    await modal.getByLabel("CNPJ", { exact: true }).fill(cnpj);
    await modal.getByRole("button", { name: "Consultar CNPJ" }).click();
    await expect(modal.getByLabel("Razão social")).toHaveValue(new RegExp(`MERCEARIA CONSOLE`));
    await expect(modal.getByLabel("Cidade")).toHaveValue("Feira de Santana");
    await modal.getByLabel("Dias de teste").fill("10");
    await modal.getByLabel("Nome", { exact: true }).fill("Ana Admin");
    await modal.getByLabel(/E-mail/).fill(emailAdmin);
    await modal.getByLabel(/Motivo/).fill("cliente fechou contrato por telefone");
    await modal.getByRole("button", { name: "Revisar e criar" }).click();
    // reconfirmação: resumo com os dados; voltar mantém o que foi digitado, confirmar cria
    await expect(modal.getByTestId("resumo-nova-empresa")).toContainText("Ana Admin");
    await conferirLayout(page, info, "nova-empresa-confirmar");
    await modal.getByRole("button", { name: "Voltar e editar" }).click();
    await expect(modal.getByLabel("Nome", { exact: true })).toHaveValue("Ana Admin");
    await modal.getByRole("button", { name: "Revisar e criar" }).click();
    await modal.getByRole("button", { name: "Confirmar criação" }).click();
    await expect(page.getByText("Empresa criada e convite enviado", { exact: true })).toBeVisible();
    const ficha = page.getByRole("dialog", { name: /MERCEARIA CONSOLE/ });
    await expect(ficha).toBeVisible();
    await expect(ficha.getByText(emailAdmin)).toBeVisible();
    await expect(ficha.getByText("Empresa criada")).toBeVisible();
    await page.keyboard.press("Escape");
    await expect(ficha).toBeHidden();

    // o convite chegou: o administrador escolhe a senha pelo link e entra
    let corpo = "";
    await expect.poll(async () => {
      for (const { ID } of await emailsPara(request, emailAdmin)) {
        const t = await textoDoEmail(request, ID);
        if (t.includes("/redefinir-senha?token=")) { corpo = t; break; }
      }
      return corpo;
    }, { timeout: 20_000 }).toContain("/redefinir-senha?token=");
    const token = corpo.match(/token=([A-Za-z0-9_-]+)/)![1];
    const def = await request.post(API + "/v1/auth/senha/redefinir", { data: { token, senha: SENHA } });
    expect(def.status(), await def.text()).toBe(204);
    const login = await request.post(API + "/v1/auth/login?modo=token", { data: { email: emailAdmin, senha: SENHA } });
    expect(login.status()).toBe(200);

    // o mesmo CNPJ não passa de novo: mensagem clara, nada criado
    await page.getByRole("button", { name: "Nova empresa" }).click();
    const modal2 = page.getByRole("dialog", { name: "Nova empresa" });
    await modal2.getByLabel("CNPJ", { exact: true }).fill(cnpj);
    await modal2.getByLabel("Razão social").fill("Outra Razão Ltda");
    await modal2.getByLabel("Nome", { exact: true }).fill("Outro Admin");
    await modal2.getByLabel(/E-mail/).fill(destinatarioUnico("novaemp2"));
    await modal2.getByLabel(/Motivo/).fill("tentativa com o mesmo CNPJ");
    await modal2.getByRole("button", { name: "Revisar e criar" }).click();
    await modal2.getByRole("button", { name: "Confirmar criação" }).click();
    await expect(modal2.getByRole("alert").filter({ hasText: "CNPJ já está cadastrado" })).toBeVisible();
    // o foco continua no modal depois da recusa: o Esc fecha
    await page.keyboard.press("Escape");
    await descartarPreenchido(modal2);
    await expect(modal2).toBeHidden();

    // a auditoria registra a criação
    await irPara(page, /Registro de auditoria/);
    await expect(page.getByText("Empresa criada", { exact: true }).first()).toBeVisible();
    await expect(page.getByText("cliente fechou contrato por telefone").first()).toBeVisible();
  });

  test("melhorias (MEL-02): sem token do GitHub mostra «Configuração pendente», sem erro; quem não é dono não vê a API", async ({ page, request }, info) => {
    // A CI não tem token do GitHub: a lista, o detalhe e a criação com GitHub falso são cobertos pelos testes Go (melhorias_console_test.go).
    const { email, segredo } = await criarDono(page, request, info);
    const API = await apiUrl(request);
    const comum = await cadastrar(request, `Comum Melhorias ${info.project.name} ${run}`, `comum-mel.${info.project.name}.${run}@nitrous.test`);
    const r = await request.get(API + "/v1/plataforma/melhorias", { headers: { Authorization: `Bearer ${comum}` } });
    expect(r.status()).toBe(404);

    await entrarNoConsole(page, email, segredo);
    await irPara(page, /^Melhorias$/);
    await expect(page.getByRole("heading", { level: 1, name: "Melhorias" })).toBeVisible();
    await expect(page.getByText("Configuração pendente")).toBeVisible();
    await expect(page.getByRole("button", { name: "Nova ideia" })).toBeDisabled();
    await expect(page.locator(".err-box")).toHaveCount(0);
    await conferirLayout(page, info, "melhorias");
  });

  test("acesso de suporte (CD-17): a empresa permite, o dono entra só para consulta, nada é gravado e a faixa encerra", async ({ page, request, browser }, info) => {
    const { email, segredo } = await criarDono(page, request, info);
    const empresa = `Consulta Somente Leitura ${info.project.name} ${run}`;
    const admin = `atendida.${info.project.name}.${run}@nitrous.test`;
    await cadastrar(request, empresa, admin);
    // registros de verdade para o suporte abrir: cliente, produto, venda e nota
    const api = await apiLogada(request, admin);
    await api.put("/fiscal/config", configFiscal(`${empresa} Ltda`, empresa, CNPJ_LOJA, { infoNfe: INFO_NFE_SIMPLES }));
    const [loja] = await api.get("/lojas");
    const [tabela] = await api.get("/tabelas-preco");
    const unidades = await api.get("/unidades");
    const produto = await api.post("/produtos", { nome: "Arroz do Suporte", ncm: "10063021", origem: 0, unidade_id: unidades.find((u: { sigla: string }) => u.sigla === "UN").id, custo: "10,00",
      precos: [{ tabela_id: tabela.id, valor: "20,00" }], lojas: [{ loja_id: loja.id, atual: "50" }] });
    const cliente = await api.post("/clientes", { tipo_pessoa: "PF", nome: "Ana do Suporte", documento: "123.456.789-09", celular: "(75) 99104-9960", email: `ana.${info.project.name}.${run}@nitrous.test` });
    const venda = await api.post("/vendas", { cliente_id: cliente.id, data: "2026-11-09", itens: [{ item_id: produto.id, quantidade: "1" }] });
    const naturezas = await api.get("/fiscal/naturezas?per_page=100");
    const nota = await api.post("/fiscal/nfe", { natureza_id: naturezas.items.find((n: { nome: string }) => n.nome === "Venda de mercadoria").id,
      destinatario: destinatarioFiscal("Comercial do Suporte Ltda"), itens: [{ item_id: produto.id, quantidade: "1", valor_unit: "20,00" }] });
    await entrarNoConsole(page, email, segredo);

    // o dono liga o recurso na plataforma (nasce desligado)
    await irPara(page, /Recursos em teste/);
    await page.getByRole("button", { name: "Novo recurso" }).click();
    const rec = page.getByRole("dialog", { name: "Novo recurso" });
    await rec.getByLabel(/^Chave/).fill("acesso-suporte");
    await rec.getByLabel("Nome", { exact: true }).fill("Acesso de suporte");
    await rec.getByLabel("Abrangência").selectOption("todas");
    await rec.getByLabel(/Motivo/).fill("ligar o acesso de suporte para o teste");
    await rec.getByRole("button", { name: "Salvar recurso" }).click();
    await expect(page.getByText("Recurso salvo", { exact: true })).toBeVisible();

    // a empresa permite em Configurações gerais
    const erp = await contextoDoPerfil(browser, info);
    const tela = await erp.newPage();
    await entrar(tela, admin, { aguardarSaida: true });
    await tela.goto("/configuracoes/gerais");
    const cartao = tela.getByTestId("gerais-suporte");
    await cartao.getByRole("switch", { name: "Permitir o acesso de suporte" }).click();
    await expect(tela.getByText("Acesso de suporte permitido.")).toBeVisible();
    await semRolagemLateral(tela, { mensagem: "gerais com o acesso de suporte" });

    // o dono abre a ficha da empresa, informa o motivo e recebe o link de uso único
    await irPara(page, /^Empresas$/);
    await page.getByRole("searchbox", { name: "Buscar empresa" }).fill(empresa);
    await page.getByRole("row", { name: new RegExp(`Abrir ${empresa}`) }).click();
    const secao = page.getByTestId("console-suporte");
    await secao.getByRole("button", { name: "Entrar como suporte" }).click();
    const modal = page.getByRole("dialog", { name: "Entrar como suporte" });
    await modal.getByLabel(/Motivo/).fill("ajudar a conferir um relatório com o cliente");
    await modal.getByRole("button", { name: "Gerar acesso" }).click();
    const href = await secao.getByRole("link", { name: "Acesso à conta" }).getAttribute("href");

    const aba = await contextoDoPerfil(browser, info);
    const sup = await aba.newPage();
    // SUP-01: o que a aba de suporte deixa no aparelho (o contexto nasce vazio)
    const guardado = (p: typeof sup) => p.evaluate(async () => ({
      local: Object.keys(localStorage),
      sessao: Object.keys(sessionStorage),
      bancos: (await indexedDB.databases()).map((b) => b.name),
      caches: await caches.keys(),
    }));
    await sup.goto("/suporte-entrar" + new URL(href!).hash);
    const faixa = sup.getByTestId("faixa-suporte");
    await expect(faixa).toContainText("Somente leitura");
    await expect(faixa).toContainText(empresa);
    // cai numa tela que funciona (não no painel) e abre um registro de cada: venda, cliente, produto e nota
    await expect(sup).toHaveURL(/\/vendas$/);
    const falhas: string[] = [];
    sup.on("response", (r) => {
      if (r.url().includes("/v1/") && r.status() >= 500) falhas.push(`${r.status()} ${r.url()}`);
    });
    // «#conteudo» e não o marco «main»: as telas do celular têm um <main> próprio dentro dele (molde `Tela`)
    for (const [rota, texto] of [
      [`/vendas/${venda.id}`, "Ana do Suporte"],
      [`/cadastros/clientes/${cliente.id}`, "Ana do Suporte"],
      [`/itens/produtos/${produto.id}`, "Arroz do Suporte"],
      [`/fiscal/nfe/${nota.id}`, "Comercial do Suporte Ltda"],
    ]) {
      await sup.goto(rota);
      await expect(sup.locator("#conteudo").getByText(texto).first(), rota).toBeVisible();
      await expect(sup.locator("#conteudo"), rota).not.toContainText("123.456.789-09");
      await expect(sup.locator("#conteudo"), rota).not.toContainText("99104-9960");
      await semRolagemLateral(sup, { mensagem: rota });
    }
    expect(falhas).toEqual([]);
    // as listas escrevem colunas e preferências: nada disso pode ficar no aparelho de quem atende
    for (const rota of ["/vendas", "/cadastros/clientes", "/itens/produtos"]) {
      await sup.goto(rota);
      await expect(sup.locator("#conteudo")).toBeVisible();
    }
    expect(await guardado(sup)).toEqual({ local: [], sessao: ["nitrous.suporte"], bancos: [], caches: [] });
    // o único cookie é o número do aparelho (PERM-20, sorteado, sem nada da empresa)
    expect((await aba.cookies()).map((c) => c.name)).toEqual(["nitrous_aparelho"]);
    await sup.goto("/configuracoes/gerais");
    await expect(faixa).toBeVisible();
    await sup.getByLabel("Registros por página").selectOption("50");
    await sup.getByRole("button", { name: "Salvar configurações" }).click();
    await expect(sup.getByText("Acesso de suporte: somente leitura. Nada foi alterado.").first()).toBeVisible();
    for (const tema of ["light", "dark"]) {
      await aplicarTema(sup, tema);
      await semRolagemLateral(sup, { mensagem: `faixa do suporte (${tema})` });
      if (perfil(info).toque) conferirAlturaDeToque((await faixa.getByRole("button", { name: "Sair" }).boundingBox())!.height, `«Sair» da faixa (${tema})`);
    }
    await faixa.getByRole("button", { name: "Sair" }).click();
    const terminou = sup.getByText("O acesso de suporte terminou. Pode fechar esta aba.");
    await expect(terminou).toBeVisible();
    // recarregar ou navegar não cai em outra conta nem no login
    for (const rota of ["/", "/login"]) {
      await sup.goto(rota);
      await expect(terminou).toBeVisible();
    }

    expect(await guardado(sup)).toEqual({ local: [], sessao: ["nitrous.suporte"], bancos: [], caches: [] });
    expect(await sup.evaluate(() => sessionStorage.getItem("nitrous.suporte"))).toBe('{"token":"","fim":0}');

    // SUP-01: o fim pelo prazo, sem ninguém clicar em «Sair»
    // o console guarda o link até ele ser aberto: abre o já usado (não vale mais) para o botão voltar
    const novoAcesso = async (motivo: string) => {
      const usado = page.waitForEvent("popup");
      await secao.getByRole("link", { name: "Acesso à conta" }).click();
      await (await usado).close();
      await secao.getByRole("button", { name: "Entrar como suporte" }).click();
      await modal.getByLabel(/Motivo/).fill(motivo);
      await modal.getByRole("button", { name: "Gerar acesso" }).click();
      return (await secao.getByRole("link", { name: "Acesso à conta" }).getAttribute("href"))!;
    };
    const segundoHref = await novoAcesso("conferir o fim do acesso pelo prazo");
    const outraAba = await contextoDoPerfil(browser, info);
    const vence = await outraAba.newPage();
    await vence.clock.install(); // o relógio anda normalmente até o salto
    await vence.goto("/suporte-entrar" + new URL(segundoHref).hash);
    await expect(vence.getByTestId("faixa-suporte")).toBeVisible();
    await vence.goto(`/cadastros/clientes/${cliente.id}`);
    await expect(vence.getByRole("main").getByText("Ana do Suporte").first()).toBeVisible();
    const token = await vence.evaluate(() => (JSON.parse(sessionStorage.getItem("nitrous.suporte")!) as { token: string }).token);
    const comToken = { headers: { Authorization: `Bearer ${token}` } };
    expect((await vence.request.get("/v1/auth/me", comToken)).status()).toBe(200);
    await vence.clock.fastForward("31:00");
    await expect(vence).toHaveURL(/\/suporte-entrar$/);
    await expect(vence.getByText("O acesso de suporte terminou. Pode fechar esta aba.")).toBeVisible();
    await expect(vence.locator("body")).not.toContainText("Ana do Suporte");
    // o relógio do servidor não andou: o token só deixa de valer se o aviso de fim da aba chegou. A resposta dele não se espera na
    // página, que já está saindo (o navegador pode não entregar o evento de um pedido «keepalive»)
    await expect.poll(async () => (await vence.request.get("/v1/auth/me", comToken)).status()).toBe(401);
    expect(await guardado(vence)).toEqual({ local: [], sessao: ["nitrous.suporte"], bancos: [], caches: [] });
    // «voltar» do navegador não traz a tela antiga
    await vence.goBack();
    await expect(vence.getByText("O acesso de suporte terminou. Pode fechar esta aba.")).toBeVisible();
    await expect(vence.locator("body")).not.toContainText("Ana do Suporte");
    await outraAba.close();

    // a empresa desliga a permissão: a aba sai pela pergunta da faixa, sem a pessoa tocar em nada
    const terceiroHref = await novoAcesso("conferir o fim do acesso pela empresa");
    const revogada = await contextoDoPerfil(browser, info);
    const parada = await revogada.newPage();
    await parada.clock.install();
    // «Reportar problema» só aparece com o relato configurado
    await parada.route("**/v1/publico/observabilidade", (r) => r.fulfill({
      json: { dsn: "https://chave@relatos.invalid/4", environment: "test", release: "e2e", traces_sample_rate: 0, replays_on_error_sample_rate: 0 },
    }));
    await parada.route("https://relatos.invalid/**", (r) => r.fulfill({ body: "{}" }));
    await parada.goto("/suporte-entrar" + new URL(terceiroHref).hash);
    await expect(parada.getByTestId("faixa-suporte")).toBeVisible();
    await parada.goto(`/cadastros/clientes/${cliente.id}`);
    await expect(parada.getByRole("main").getByText("Ana do Suporte").first()).toBeVisible();
    // SUP-02: sem internet, a aba de suporte não guarda o relato de quem atende, e o diálogo diz isso
    // CEL-04: a ficha do cliente no celular tem o próprio topo; o «Voltar» devolve a uma tela com o menu da conta
    if (await ehCelular(parada)) await parada.getByRole("button", { name: "Voltar" }).click();
    if (perfil(info).toque) await abrirContaNoToque(parada);
    else await parada.getByTestId("menu-conta").click();
    await parada.getByRole("button", { name: "Reportar problema" }).click();
    const relato = parada.getByRole("dialog", { name: "Reportar problema" });
    await relato.getByRole("textbox", { name: /Descrição do problema/ }).fill("Relato sem internet no suporte");
    await revogada.setOffline(true);
    await expect(relato.getByText(/No acesso de suporte o relato não é salvo neste aparelho/)).toBeVisible();
    await expect(relato.getByRole("button", { name: "Enviar", exact: true })).toBeDisabled();
    await revogada.setOffline(false);
    await relato.getByRole("button", { name: "Cancelar" }).click();
    await cartao.getByRole("switch", { name: "Permitir o acesso de suporte" }).click();
    await expect(tela.getByText("Acesso de suporte bloqueado.")).toBeVisible();
    await parada.clock.fastForward("00:31"); // uma batida da faixa (30 s), antes da do sino (60 s)
    await expect(parada).toHaveURL(/\/suporte-entrar$/);
    await expect(parada.getByText("O acesso de suporte terminou. Pode fechar esta aba.")).toBeVisible();
    await expect(parada.locator("body")).not.toContainText("Ana do Suporte");
    expect(await guardado(parada)).toEqual({ local: [], sessao: ["nitrous.suporte"], bancos: [], caches: [] });
    await revogada.close();

    // a empresa vê quem entrou e o motivo
    await tela.reload();
    await expect(tela.getByTestId("gerais-suporte")).toContainText("ajudar a conferir um relatório com o cliente");
    await aba.close();
    await erp.close();
  });

  test("página de status (CD-19): desligada por padrão, incidente no console, leitura pública sem login e estados de falha", async ({ page, request }, info) => {
    const { email, segredo } = await criarDono(page, request, info);
    const titulo = `Instabilidade ${info.project.name} ${run}`;
    const conferirPublica = async (nome: string) => {
      for (const tema of ["light", "dark"]) {
        await aplicarTema(page, tema);
        if (perfil(info).toque) await verificaLayout(page, { navegacao: ".pesquisa-card .btn", conteudo: ".pesquisa-card" });
        else await semRolagemLateral(page, { mensagem: `${nome} (${tema}): rolagem horizontal da página` });
      }
      await aplicarTema(page, "light");
    };

    await entrarNoConsole(page, email, segredo);
    await irPara(page, /Página de status/);
    await expect(page.getByRole("heading", { level: 1, name: "Página de status" })).toBeVisible();
    // a publicação é uma só para a plataforma: o perfil anterior a deixa desligada no fim
    await expect(page.getByText("Não publicada", { exact: true })).toBeVisible();
    await conferirLayout(page, info, "status-console");

    await page.goto("/status");
    await expect(page.getByRole("heading", { name: "Página de status indisponível." })).toBeVisible();
    await conferirPublica("status-desligado");

    await page.goto(CONSOLE + "/#/status");
    await page.getByRole("button", { name: "Publicar a página" }).click();
    let modal = page.getByRole("dialog");
    await modal.getByRole("textbox", { name: /Motivo/ }).fill("abrindo a página ao público");
    await modal.getByRole("button", { name: "Publicar", exact: true }).click();
    await expect(page.getByText("Publicada", { exact: true })).toBeVisible();

    await page.getByRole("button", { name: "Novo incidente" }).click();
    modal = page.getByRole("dialog");
    await modal.getByRole("textbox", { name: "Título público" }).fill(titulo);
    await modal.getByRole("textbox", { name: "Mensagem ao público" }).fill("Estamos verificando a lentidão.");
    await modal.getByRole("checkbox", { name: "Sistema (site e aplicativo)" }).check();
    await modal.getByRole("textbox", { name: /Motivo/ }).fill("avisando os clientes da lentidão");
    await conferirLayout(page, info, "status-incidente");
    await modal.getByRole("button", { name: "Publicar incidente" }).click();
    await expect(page.getByText(titulo)).toBeVisible();
    await conferirLayout(page, info, "status-console-com-incidente");

    // quem abre sem login vê o estado e o texto do dono
    await page.goto("/status");
    await expect(page.getByRole("heading", { level: 1, name: "Status do serviço" })).toBeVisible();
    await expect(page.getByTestId("status-geral")).toHaveText("Há instabilidade em parte do serviço.");
    await expect(page.getByTestId("status-sistema")).toContainText("Instável");
    await expect(page.getByTestId("status-banco")).toContainText("Operacional");
    await expect(page.getByRole("heading", { name: titulo })).toBeVisible();
    await expect(page.getByTestId("status-verificado")).toContainText("Última verificação");
    await conferirPublica("status-publico");

    // verificação antiga no servidor: nunca «operacional»
    await page.route("**/v1/publico/status", (r) => r.fulfill({ json: { verificado_em: "2026-01-01T12:00:00-03:00", componentes: [], incidentes: [] } }));
    await page.reload();
    await expect(page.getByTestId("status-geral")).toContainText("Sem verificação recente");
    await expect(page.getByTestId("status-sistema")).toHaveCount(0);
    await expect(page.getByTestId("status-verificado")).toContainText("01/01/2026");

    // incidente em andamento num componente que nem aparece na lista muda o título; o que não dá para confirmar não é «tudo certo»
    const comuns = [{ id: "sistema", nome: "Sistema (site e aplicativo)", estado: "operacional" }];
    const aberto = { tipo: "incidente", impacto: "degradado", titulo: "Falha nas mensagens", componentes: ["Mensagens por WhatsApp"], inicio: "2026-01-01T12:00:00-03:00", atualizacoes: [] };
    await page.unrouteAll({ behavior: "wait" });
    await page.route("**/v1/publico/status", (r) => r.fulfill({ json: { verificado_em: "2026-01-01T12:00:00-03:00", componentes: comuns, incidentes: [aberto] } }));
    await page.reload();
    await expect(page.getByTestId("status-geral")).toHaveText("Há instabilidade em parte do serviço.");
    await page.unrouteAll({ behavior: "wait" });
    await page.route("**/v1/publico/status", (r) => r.fulfill({ json: { componentes: [...comuns, { id: "banco", nome: "Banco de dados", estado: "sem_informacao" }], incidentes: [] } }));
    await page.reload();
    await expect(page.getByTestId("status-geral")).toHaveText("Não é possível confirmar todos os serviços no momento.");
    await expect(page.getByTestId("status-banco")).toContainText("Sem informação");

    // API fora: a página diz que não conseguiu consultar e não mostra componentes
    await page.unrouteAll({ behavior: "wait" });
    await page.route("**/v1/publico/status", (r) => r.abort());
    await page.reload();
    await expect(page.getByTestId("status-geral")).toHaveText("Não foi possível consultar o status.");
    await expect(page.getByTestId("status-sistema")).toHaveCount(0);
    await conferirPublica("status-sem-api");
    await page.unrouteAll({ behavior: "wait" });
    await page.getByRole("button", { name: "Tentar novamente" }).click();
    await expect(page.getByTestId("status-sistema")).toBeVisible();

    // encerra e retira do ar (deixa a plataforma como estava)
    await page.goto(CONSOLE + "/#/status");
    await page.getByRole("button", { name: `Atualizar ${titulo}` }).click();
    modal = page.getByRole("dialog");
    await modal.getByRole("textbox", { name: "Atualização pública" }).fill("Normalizado.");
    await modal.getByRole("checkbox", { name: "Encerrar o incidente" }).check();
    await modal.getByRole("textbox", { name: /Motivo/ }).fill("problema resolvido pela equipe");
    await modal.getByRole("button", { name: "Publicar atualização" }).click();
    await expect(page.getByRole("button", { name: `Atualizar ${titulo}` })).toHaveCount(0);
    await page.getByRole("button", { name: "Retirar do ar" }).click();
    modal = page.getByRole("dialog");
    await modal.getByRole("textbox", { name: /Motivo/ }).fill("fim do teste da página");
    await modal.getByRole("button", { name: "Retirar", exact: true }).click();
    await expect(page.getByText("Não publicada", { exact: true })).toBeVisible();
  });

  test("passkey: desligada por padrão; ligar, adicionar, entrar sem senha e remover", async ({ page, request }, info) => {
    const { email, segredo } = await criarDono(page, request, info);
    // WebAuthn não aceita endereço IP: o console é aberto pelo nome da própria máquina
    const base = CONSOLE.replace("127.0.0.1", "localhost");

    // desligada: a tela de entrada é a de sempre (a chave vale para a plataforma e outro perfil pode já tê-la ligado: resposta simulada)
    await page.route("**/v1/plataforma/passkey", (r) => r.fulfill({ json: { ligada: false } }));
    await page.goto(base + "/");
    await expect(page.getByRole("button", { name: "Entrar com passkey (em breve)" })).toHaveAttribute("aria-disabled", "true");
    await page.unrouteAll({ behavior: "wait" });

    // autenticador virtual do Chromium: passkey no aparelho, com verificação do usuário
    const cdp = await page.context().newCDPSession(page);
    await cdp.send("WebAuthn.enable");
    await cdp.send("WebAuthn.addVirtualAuthenticator", {
      options: { protocol: "ctap2", transport: "internal", hasResidentKey: true, hasUserVerification: true, isUserVerified: true, automaticPresenceSimulation: true },
    });

    await entrarNoConsole(page, email, segredo, base);
    await irPara(page, /Passkeys/);
    await expect(page.getByRole("heading", { level: 1, name: "Passkeys" })).toBeVisible();
    const ligar = page.getByRole("button", { name: "Ativar", exact: true });
    const desligar = page.getByRole("button", { name: "Desativar", exact: true });
    await expect(ligar.or(desligar)).toBeVisible();
    const modal = page.getByRole("dialog");
    if (await ligar.isVisible()) {
      await ligar.click();
      await modal.getByLabel("Código do aplicativo autenticador").fill(await codigoDoDono(page, segredo));
      await modal.getByLabel(/Motivo/).fill("Entrar com a digital do aparelho");
      await modal.getByRole("button", { name: "Ativar", exact: true }).click();
    }
    await expect(desligar).toBeVisible();

    const nome = `Aparelho ${info.project.name} ${run}`;
    await page.getByRole("button", { name: "Adicionar passkey" }).click();
    await modal.getByLabel("Nome").fill(nome);
    await modal.getByLabel("Código do aplicativo autenticador").fill("000000");
    await modal.getByRole("button", { name: "Continuar" }).click();
    await expect(modal.getByRole("alert")).toContainText("Código incorreto");
    await modal.getByLabel("Código do aplicativo autenticador").fill(await codigoDoDono(page, segredo));
    await modal.getByRole("button", { name: "Continuar" }).click();
    const linha = page.getByRole("listitem").filter({ hasText: nome });
    await expect(linha).toContainText("ainda não usada");
    await assentar(page);
    await conferirLayout(page, info, "passkeys");

    // sai e volta só com a passkey
    await irPara(page, "Sair");
    const entrarCom = page.getByRole("button", { name: "Entrar com passkey", exact: true });
    await expect(entrarCom).toBeVisible();
    await assentar(page);
    await conferirLayout(page, info, "login-passkey");
    await entrarCom.click();
    // «Sair» mantém o endereço: quem entra de novo volta à tela em que estava
    await expect(page.getByRole("heading", { level: 1, name: "Passkeys" })).toBeVisible();
    await expect(linha).toContainText("usada em");
    await page.getByRole("button", { name: `Remover ${nome}` }).click();
    await modal.getByLabel(/Motivo/).fill("Fim do teste deste aparelho");
    await modal.getByRole("button", { name: "Remover", exact: true }).click();
    await expect(linha).toHaveCount(0);

    // «Encerrar as outras» no ERP (mesmo host, outra porta: o cookie da sessão é o mesmo) avisa das passkeys que restam e remove todas
    await page.getByRole("button", { name: "Adicionar passkey" }).click();
    await modal.getByLabel("Nome").fill(nome);
    await modal.getByLabel("Código do aplicativo autenticador").fill(await codigoDoDono(page, segredo));
    await modal.getByRole("button", { name: "Continuar" }).click();
    await expect(linha).toContainText("ainda não usada");
    const erp = (info.project.use.baseURL ?? "http://localhost:5173").replace("127.0.0.1", "localhost").replace(/\/$/, "");
    await page.goto(erp + "/configuracoes/seguranca?aba=sessoes");
    await page.getByRole("button", { name: "Encerrar as outras" }).click();
    await modal.getByRole("button", { name: "Encerrar as outras" }).click();
    const aviso = modal.filter({ hasText: "Você ainda tem 1 passkey do console" });
    await expect(aviso).toBeVisible();
    await semRolagemLateral(page);
    await aviso.getByRole("button", { name: "Remover todas" }).click();
    await expect(page.getByText("1 passkey removida.")).toBeVisible();
    await page.goto(base + "/#/passkeys");
    await expect(page.getByRole("heading", { level: 1, name: "Passkeys" })).toBeVisible();
    await expect(page.getByText("Nenhuma passkey", { exact: true })).toBeVisible();

    // a passkey removida não entra mais; a senha com o código continua entrando
    await irPara(page, "Sair");
    await entrarCom.click();
    await expect(page.getByRole("alert").filter({ hasText: /Não foi possível entrar com a passkey/ })).toBeVisible();
    await entrarNoConsole(page, email, segredo, base);
  });
});
