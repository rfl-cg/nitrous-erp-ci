// SONDA DO REVISOR (não entra no pacote). Cada teste registra o que viu e afirma o comportamento prometido.
import { expect, test, type APIRequestContext, type Page, type TestInfo } from "@playwright/test";
import { empresaPorApi } from "./helpers/api-empresa";
import { entrar } from "./helpers/empresa";
import { respostaProblema } from "./helpers/falhar-rota";
import { TEMPO } from "./helpers/tempos";
import { cortinaSaiu, pedirNoTopo } from "./helpers/troca-loja";

const dorme = (ms: number) => new Promise<void>((r) => setTimeout(r, ms));
const URL_NOVO = "/financeiro/contas-a-pagar/novo";
const ROTA_PAGAR = "**/v1/financeiro/contas-a-pagar";

async function preparar(page: Page, request: APIRequestContext, info: TestInfo, prefixo: string, a = "Matriz Sonda", b = "Filial Sonda") {
  const api = await empresaPorApi(request, { prefixo, empresa: a, nome: "Admin Sonda" }, info);
  await api.post("/lojas", { nome: b });
  const lojas = (await api.get("/lojas")) as { id: string; nome: string }[];
  const lojaA = lojas.find((l) => l.nome !== b)!;
  const lojaB = lojas.find((l) => l.nome === b)!;
  const contas = (await api.get("/financeiro/contas-bancarias")) as { items: { id: string; nome: string }[] };
  for (const c of contas.items) await api.put(`/financeiro/contas-bancarias/${c.id}`, { nome: c.nome, loja_ids: [lojaA.id, lojaB.id] });
  await entrar(page, api.email, { aguardarSaida: true });
  if (prefixo !== "sonda1" && prefixo !== "sonda3" && !(await page.getByTestId("loja-atual").locator(".n").innerText()).includes(lojaA.nome.slice(0, 20))) {
    await page.goto("/orcamentos");
    await pedirNoTopo(page, lojaA.nome);
    await cortinaSaiu(page);
  }
  console.log("PREP", prefixo, "topo:", (await page.getByTestId("loja-atual").innerText()).replace(/\s+/g, " ").slice(0, 60));
  return { api, a: lojaA.nome, b, lojaA, lojaB };
}

async function preencher(page: Page, descricao: string) {
  await page.getByLabel("Descrição do pagamento").fill(descricao);
  await page.getByTestId("lanc-valor").fill("150,00");
  await page.getByTestId("lanc-plano").selectOption({ label: "1.1.1 - Aluguel" });
}

async function vencerToken(page: Page, rota = ROTA_PAGAR, metodo = "POST") {
  let venceu = false;
  await page.route(rota, (r) => {
    if (venceu || r.request().method() !== metodo) return r.fallback();
    venceu = true;
    return r.fulfill(respostaProblema(401, "Unauthorized"));
  });
}

async function trocarNaOutraAba(page: Page, nome: string) {
  const outra = await page.context().newPage();
  await outra.goto("/orcamentos");
  await pedirNoTopo(outra, nome);
  await cortinaSaiu(outra);
  await expect(outra.getByTestId("loja-atual").locator(".n")).toContainText(nome);
  await outra.close();
}

const texto = async (page: Page, id: string) => ((await page.getByTestId(id).count()) ? (await page.getByTestId(id).innerText()).replace(/\s+/g, " ") : "(sem janela)");

test("S1 loja da tela inativada com o formulário aberto: dá para gravar sem perder o digitado", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const { api, b, lojaB } = await preparar(page, request, info, "sonda1");
  await page.goto("/orcamentos");
  await pedirNoTopo(page, b);
  await cortinaSaiu(page);
  await page.goto(URL_NOVO);
  await preencher(page, "Conta digitada antes de a loja ser inativada");
  await api.put(`/lojas/${lojaB.id}`, { nome: b, ativo: false });
  await vencerToken(page);
  await page.getByTestId("salvar-lancamento").click();
  await expect(page.getByTestId("loja-mudou")).toBeVisible();
  await expect(page.getByTestId("loja-mudou").getByRole("button").first()).toBeVisible();
  await dorme(1500);
  const titulo = await page.getByRole("dialog").first().locator("h2, h3").first().innerText().catch(() => "?");
  console.log("S1 titulo:", titulo, "| janela:", await texto(page, "loja-mudou"));
  await info.attach("s1-janela", { body: await page.screenshot(), contentType: "image/png" });
  expect.soft(titulo, "título da janela").toContain("A loja mudou");
  expect.soft(await page.getByTestId("loja-mudou").getByRole("button", { name: /^Gravar na / }).count(), "há como gravar na loja atual").toBe(1);
  const voltar = page.getByTestId("loja-mudou").getByRole("button", { name: /^Voltar para/ });
  if (await voltar.count()) {
    await voltar.click();
    await dorme(3000);
    console.log("S1 depois de voltar | url:", new URL(page.url()).pathname, "| janela:", await texto(page, "loja-mudou"),
      "| avisos:", (await page.locator(".toast").allInnerTexts()).join(" / "),
      "| descricao:", await page.getByLabel("Descrição do pagamento").inputValue().catch(() => "(sumiu)"));
    await info.attach("s1-depois-de-voltar", { body: await page.screenshot(), contentType: "image/png" });
    const cancelar = page.getByTestId("loja-mudou").getByRole("button", { name: "Cancelar" });
    if (await cancelar.count()) await cancelar.click();
    if (await page.getByTestId("salvar-lancamento").count()) {
      await page.getByTestId("salvar-lancamento").click();
      await dorme(3000);
      console.log("S1 salvar de novo | url:", new URL(page.url()).pathname, "| janela:", await texto(page, "loja-mudou"));
    }
  }
  expect.soft(new URL(page.url()).pathname, "a conta acabou gravada").toMatch(/contas-a-pagar\/[0-9a-f-]{36}$/);
});

test("S2 Dados da empresa (por loja): trocar com algo digitado pergunta ou mantém", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const { b } = await preparar(page, request, info, "sonda2");
  await page.goto("/configuracoes/empresa");
  const campo = page.getByLabel("CEP", { exact: true });
  await campo.fill("1234");
  const numero = page.getByLabel("Número", { exact: true });
  await numero.fill("9876");
  await pedirNoTopo(page, b);
  await dorme(1500);
  const perguntou = await page.getByTestId("escolha-loja").count();
  if (!perguntou) await cortinaSaiu(page);
  const depois = await numero.inputValue().catch(() => "(sumiu)");
  console.log("S2 perguntou:", perguntou, "| numero depois:", JSON.stringify(depois), "| topo:", await page.getByTestId("loja-atual").innerText().catch(() => "?"), "| select Loja:", await page.locator("main select").first().evaluate((el: HTMLSelectElement) => el.selectedOptions?.[0]?.text, undefined, { timeout: 3000 }).catch(() => "?"), "| dialogos:", (await page.getByRole("dialog").allInnerTexts()).join(" / ").replace(/\s+/g, " ").slice(0, 300));
  await dorme(3000);
  console.log("S2 3s depois: numero:", await numero.inputValue().catch(() => "(sumiu)"), "| select Loja:", await page.locator("main select").first().evaluate((el: HTMLSelectElement) => el.selectedOptions?.[0]?.text, undefined, { timeout: 3000 }).catch(() => "?"));
  expect.soft(perguntou === 1 || depois === "9876", "não perde o digitado em silêncio").toBeTruthy();
});

test("S3 Numerações (por loja): «Trocar e levar» leva o que foi digitado", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const { api, a, b } = await preparar(page, request, info, "sonda3");
  const n = (await api.get("/config/numeracoes")) as { atualizado_em: string };
  await api.put("/config/numeracoes/modo", { modo: "loja", versao: n.atualizado_em });
  await page.goto("/configuracoes/numeracoes");
  const campo = page.getByRole("textbox", { name: /^Último número de or[çc]amento/i }).first();
  await expect(campo).toBeVisible();
  await pedirNoTopo(page, b);
  await cortinaSaiu(page);
  await campo.fill("70");
  await page.getByRole("button", { name: /Salvar/ }).first().click();
  await dorme(2000);
  await pedirNoTopo(page, a);
  await cortinaSaiu(page);
  await expect(campo).toHaveValue("0");
  await campo.fill("15");
  await pedirNoTopo(page, b);
  const janela = page.getByTestId("escolha-loja");
  await expect(janela).toBeVisible();
  const temLevar = await janela.getByRole("button", { name: /^Trocar e levar/ }).count();
  console.log("S3 oferece levar numa tela de ajuste por loja:", temLevar);
  if (temLevar) {
    await janela.getByRole("button", { name: /^Trocar e levar/ }).click();
    await cortinaSaiu(page);
    await dorme(2000);
    console.log("S3 campo depois de levar (digitado 15, loja B tinha 70):", await campo.inputValue());
    expect.soft(await campo.inputValue(), "levar leva o digitado").toBe("15");
  }
});

test("S4 cadastro novo com o token renovado e «quem sou eu» velho: o topo e a gravação concordam", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const { b } = await preparar(page, request, info, "sonda4");
  await page.clock.install();
  await page.goto("/financeiro/contas-a-pagar");
  await expect(page.getByTestId("loja-atual")).toBeVisible();
  await trocarNaOutraAba(page, b);
  await page.clock.fastForward("06:00");
  // navegação no cliente para um formulário novo (sem recarregar a aba)
  await page.keyboard.press("n");
  await dorme(1500);
  if (!page.url().endsWith("/novo")) {
    console.log("S4 atalho n não navegou; pulado");
    return;
  }
  await preencher(page, "Conta nova depois da troca em outra aba");
  console.log("S4 topo antes de salvar:", await page.getByTestId("loja-atual").locator(".n").innerText());
  await vencerToken(page);
  await page.getByTestId("salvar-lancamento").click();
  await dorme(3000);
  console.log("S4 janela:", await texto(page, "loja-mudou"), "| topo:", await page.getByTestId("loja-atual").locator(".n").innerText().catch(() => "?"), "| url:", new URL(page.url()).pathname);
  await info.attach("s4", { body: await page.screenshot(), contentType: "image/png" });
});

test("S5 telas das duas janelas, nomes de 120 letras, claro e escuro", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const a = "Matriz Sonda";
  const b = "Comercial Atacadista e Distribuidora de Materiais de Construção Elétricos e Hidráulicos Zona Sul e Região Metropolitana X".padEnd(120, "Y").slice(0, 120).replace(/ $/, "Z");
  await preparar(page, request, info, "sonda5", a, b);
  const projeto = info.project.name;
  const nativo = page.viewportSize()!;
  // toque:ok sonda do revisor, não entra no repositório
  const tamanhos = projeto === "desktop"
    ? [{ width: 1920, height: 1080 }, { width: 1366, height: 768 }, { width: 1536, height: 864 }, { width: 1093, height: 614 }]
    : [nativo, { width: Math.round(nativo.width / 1.25), height: Math.round(nativo.height / 1.25) }];
  const foto = async (nome: string, botoes: string) => {
    for (const tema of ["light", "dark"]) {
      for (const t of tamanhos) {
        await page.setViewportSize(t);
        // roteiro:tema:ok sonda do revisor
        await page.evaluate((x) => { document.documentElement.dataset.theme = x; }, tema);
        await dorme(350);
        const fora = await page.getByTestId(botoes).evaluate((el) => {
          const r: string[] = [];
          for (const x of el.querySelectorAll("button")) {
            const c = x.getBoundingClientRect();
            if (c.left < 0 || c.right > innerWidth || c.bottom > innerHeight || c.top < 0) r.push(x.textContent!.slice(0, 25) + " fora");
            if (x.scrollWidth - x.clientWidth > 1) r.push(x.textContent!.slice(0, 25) + " estoura");
          }
          return r;
        });
        console.log(`S5 ${nome} ${projeto} ${t.width}x${t.height} ${tema}:`, fora.length ? fora.join("; ") : "ok");
        await info.attach(`${nome}-${t.width}x${t.height}-${tema}`, { body: await page.screenshot(), contentType: "image/png" });
      }
    }
    await page.setViewportSize(nativo);
    // roteiro:tema:ok sonda do revisor
    await page.evaluate(() => { document.documentElement.dataset.theme = "light"; });
  };
  await page.goto(URL_NOVO);
  await preencher(page, "Para a foto");
  await pedirNoTopo(page, b.slice(0, 40));
  await expect(page.getByTestId("escolha-loja")).toBeVisible();
  console.log("S5 foco na troca:", await page.evaluate(() => document.activeElement?.textContent?.slice(0, 30)));
  await foto("troca", "escolha-loja");
  await page.getByTestId("escolha-loja").getByRole("button", { name: /^Continuar/ }).click();
  await expect(page.getByTestId("escolha-loja")).toHaveCount(0);
  await trocarNaOutraAba(page, b.slice(0, 40));
  await vencerToken(page);
  await page.getByTestId("salvar-lancamento").click();
  await expect(page.getByTestId("loja-mudou").getByRole("button").first()).toBeVisible();
  await dorme(800);
  console.log("S5 foco na recusa:", await page.evaluate(() => document.activeElement?.textContent?.slice(0, 30)), "| texto:", await texto(page, "loja-mudou"));
  await foto("recusa", "loja-mudou");
  // voltar com o servidor fora: a janela fica, avisa e permite tentar de novo
  await page.route("**/v1/auth/refresh", (r) => r.fulfill(respostaProblema(503, "Service Unavailable", { headers: { "Retry-After": "1" } })));
  await page.getByTestId("loja-mudou").getByRole("button", { name: /^Voltar para/ }).click();
  await dorme(4000);
  console.log("S5 voltar com 503 | janela:", (await texto(page, "loja-mudou")).slice(0, 60), "| avisos:", (await page.locator(".toast").allInnerTexts()).join(" / "), "| descricao:", await page.getByLabel("Descrição do pagamento").inputValue().catch(() => "(sumiu)"));
  await page.unroute("**/v1/auth/refresh");
  const voltar = page.getByTestId("loja-mudou").getByRole("button", { name: /^Voltar para/ });
  if (await voltar.count()) await voltar.dblclick();
  await dorme(3000);
  console.log("S5 depois do clique duplo | url:", new URL(page.url()).pathname);
  // falha de propósito: o relatório com as fotos só sobe quando o teste reprova
  expect(false, "falha proposital da sonda de fotos").toBeTruthy();
});

test("S6 o pedaço da janela não chega (deploy no meio, sinal ruim): o app segue e o digitado fica", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const { b } = await preparar(page, request, info, "sonda6");
  let abortados = 0;
  await page.route(/EscolhaLoja[^/]*\.(js|tsx)(\?|$)/, (r) => { abortados++; return r.abort(); });
  // roteiro:pagina-erros:ok sonda do revisor
  page.on("pageerror", (e) => console.log("S6 pageerror:", e.message.slice(0, 200)));
  page.on("request", (r) => { if (/scolha/i.test(r.url())) console.log("S6 pedido:", new URL(r.url()).pathname); });
  await page.goto(URL_NOVO);
  await preencher(page, "Digitado antes do deploy");
  await pedirNoTopo(page, b);
  await dorme(3000);
  const ficou = await page.getByLabel("Descrição do pagamento").count();
  console.log("S6 abortados:", abortados, "| janela:", await page.getByTestId("escolha-loja").count(), "| topo:", await page.getByTestId("loja-atual").innerText().catch(() => "?"), "| avisos:", (await page.locator(".toast").allInnerTexts()).join(" / "), "| descricao:", await page.getByLabel("Descrição do pagamento").inputValue().catch(() => "(sumiu)"));
  console.log("S6 formulario na tela:", ficou, "| url:", new URL(page.url()).pathname, "| corpo:", (await page.locator("body").innerText()).replace(/\s+/g, " ").slice(0, 160));
  await info.attach("s6", { body: await page.screenshot(), contentType: "image/png" });
  expect.soft(ficou, "o formulário continua na tela").toBe(1);
  if (ficou) await expect.soft(page.getByLabel("Descrição do pagamento")).toHaveValue("Digitado antes do deploy");
});
