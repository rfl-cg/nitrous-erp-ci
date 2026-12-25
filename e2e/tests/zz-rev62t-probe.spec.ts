import { expect, test, type Page } from "@playwright/test";
import { hoje } from "./datas";
import { empresaPorApi } from "./helpers/api-empresa";
import { entrar } from "./helpers/empresa";
import { respostaProblema } from "./helpers/falhar-rota";
import { TEMPO } from "./helpers/tempos";

// Sondas da revisão TROCA-LOJA-62 (não entram no PR). Funcionam também na base (sem cortina).
const diz = (rotulo: string, v: unknown) => console.log(`  Error SONDA ${rotulo}: ${JSON.stringify(v)}`);
const espera = (ms: number) => new Promise((ok) => setTimeout(ok, ms));

async function pedirNoTopo(page: Page, nome: string) {
  await page.getByTestId("loja-atual").click();
  await page.locator(".pop.open button, .sheet-overlay button").filter({ hasText: nome }).click();
}

async function preparar(page: Page, request: Parameters<typeof empresaPorApi>[0], info: Parameters<typeof empresaPorApi>[2], prefixo: string) {
  const a = "Matriz Sonda";
  const b = "Zona Sonda"; // depois da matriz na ordem do nome: a pessoa entra na matriz
  const api = await empresaPorApi(request, { prefixo, empresa: a, nome: "Admin Sonda" }, info);
  await api.post("/lojas", { nome: b });
  const lojaA = ((await api.get("/lojas")) as { id: string; nome: string }[]).find((l) => l.nome !== b)!;
  await entrar(page, api.email, { aguardarSaida: true });
  return { api, a, b, lojaA };
}

for (const modo of ["toque-na-cortina", "sem-tocar"] as const) {
  test(`formulário não salvo sobrevive à troca de loja lenta (${modo})`, async ({ page, request }, info) => {
    test.setTimeout(TEMPO.fluxoMuitoLongo);
    const { b } = await preparar(page, request, info, "sondaform");
    await page.goto("/configuracoes/empresa");
    const campo = page.getByTestId("validade-links").getByLabel("Orçamento e venda (dias)");
    await expect(campo).toHaveValue("90");
    await campo.fill("45");
    await page.route("**/v1/configuracoes/links-publicos", async (rota) => {
      await espera(5000);
      await rota.continue();
    });
    await pedirNoTopo(page, b);
    const cortina = page.getByTestId("cortina-troca");
    if (modo === "toque-na-cortina") {
      await cortina.click({ timeout: 2000 }).catch(() => diz("sem cortina", true));
    }
    await espera(9000);
    diz(`valor depois da troca (${modo}); esperado 45`, await campo.inputValue());
    expect.soft(await campo.inputValue()).toBe("45");
  });
}

test("campanha em edição sobrevive à troca de loja lenta", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const { api, b } = await preparar(page, request, info, "sondacamp");
  await api.post("/marketing/campanhas-roi", { nome: "Campanha da sonda", canal: "Instagram", inicio: hoje(), fim: hoje(), ativo: true, custos: [{ data: hoje(), descricao: "Arte", valor: "10" }] }).catch((e) => diz("campanha não criada", String(e).slice(0, 300))); // data-real: só precisa ser válida
  await page.goto("/marketing/campanhas");
  await page.getByRole("button", { name: "Abrir campanha Campanha da sonda" }).click();
  const nome = page.getByLabel("Nome", { exact: false }).first();
  await expect(nome).toHaveValue("Campanha da sonda");
  await nome.fill("Nome digitado e não salvo");
  await page.route(/\/v1\/marketing\/campanhas-roi\/[0-9a-f-]{36}/, async (rota) => {
    await espera(5000);
    await rota.continue();
  });
  await pedirNoTopo(page, b);
  await espera(10_000);
  const depois = await nome.inputValue().catch(() => "(campo sumiu)");
  diz("nome da campanha depois da troca", depois);
  expect.soft(depois).toBe("Nome digitado e não salvo");
});

test("lista da loja anterior não fica sob a loja nova quando a recarga falha", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const { api, b, lojaA } = await preparar(page, request, info, "sondalista");
  const cliente = await api.post("/clientes", { tipo_pessoa: "PF", nome: "Cliente Só da Matriz" });
  const servico = await api.post("/servicos", { nome: "Serviço sonda", custo: "1", valor_venda: "100", lojas: [{ loja_id: lojaA.id }] });
  await api.post("/orcamentos", { cliente_id: cliente.id, data: hoje(), itens: [{ item_id: servico.id, quantidade: "1" }] }); // data-real: a lista abre no mês atual
  await page.goto("/orcamentos");
  const daMatriz = page.locator("main").getByText("Cliente Só da Matriz");
  await expect(daMatriz.filter({ visible: true }).first()).toBeVisible();
  await page.route(/\/v1\/orcamentos\?/, (rota) => rota.fulfill(respostaProblema(500, "erro", { detail: "falhou" })));
  await pedirNoTopo(page, b);
  await espera(6000);
  await expect(page.getByTestId("loja-atual").locator(".n")).toContainText(b);
  const n = await daMatriz.filter({ visible: true }).count();
  diz("linhas da matriz visíveis sob a filial (500)", n);
  diz("texto do main", (await page.locator("main").innerText()).replace(/\s+/g, " ").slice(0, 500));
  expect.soft(n).toBe(0);
});

test("pedaço da cortina pendurado: a tela não fica na loja antiga com o servidor na nova", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  let presos = 0;
  await page.route(/\/(assets\/cortina[^/]*\.js|src\/shell\/cortina\.ts)/, () => { presos++; /* nunca responde */ });
  const { b } = await preparar(page, request, info, "sondapedaco");
  await page.goto("/orcamentos");
  const pedido = page.waitForResponse((r) => r.url().includes("/v1/auth/refresh") && !!r.request().postData()?.includes("loja_id"));
  await pedirNoTopo(page, b);
  diz("refresh com loja_id", (await pedido).status());
  await espera(8000);
  const botao = page.getByTestId("loja-atual");
  diz("pedidos do pedaço presos / nome na tela / aria-busy", [presos, await botao.locator(".n").innerText(), await botao.getAttribute("aria-busy")]);
  await expect.soft(botao.locator(".n")).toContainText(b, { timeout: 1000 });
  await page.unrouteAll({ behavior: "ignoreErrors" });
});

test("teclado sob a cortina", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const { b } = await preparar(page, request, info, "sondatecla");
  await pedirNoTopo(page, b);
  const cortina = page.getByTestId("cortina-troca");
  await expect(cortina).toBeVisible();
  await page.keyboard.press("Enter");
  diz("com a cortina de pé, Enter: menus abertos / cortinas", [await page.locator(".pop.open").count(), await cortina.count()]);
});

test("nome comprido: centro da segunda linha com alternativas de CSS", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const { b } = await preparar(page, request, info, "sondacss");
  await pedirNoTopo(page, b);
  await expect(page.getByTestId("cortina-troca")).toHaveCount(0, { timeout: 8000 });
  for (const largura of [360, 390]) {
    await page.setViewportSize({ width: largura, height: 800 });
    const variantes: Record<string, string> = {
      atual: "",
      balance: "text-wrap:balance",
      pretty: "text-wrap:pretty",
      semAnywhere: "overflow-wrap:normal",
      inicio: "text-align:start",
    };
    for (const [nome, css] of Object.entries(variantes)) {
      const r = await page.evaluate((css) => {
        document.querySelector("#sonda")?.remove();
        const d = document.createElement("div");
        d.id = "sonda";
        d.className = "cortina";
        d.innerHTML = '<div class="cortina-pano" style="animation:none"><span class="cortina-mascara"><b style="animation:none;' + css + '">Distribuidora Zona Sul Atacado e Varejo de Materiais de Construção</b></span></div>';
        document.body.append(d);
        const t = d.querySelector("b")!.firstChild as Text;
        const linhas: { inicio: number; texto: string }[] = [];
        let topo = -1e9;
        for (let i = 0; i < t.length; i++) {
          const range = document.createRange();
          range.setStart(t, i);
          range.setEnd(t, i + 1);
          const rc = range.getBoundingClientRect();
          if (!rc.width) continue;
          if (rc.top > topo + 10) { linhas.push({ inicio: Math.round(rc.left), texto: "" }); topo = rc.top; }
          linhas[linhas.length - 1].texto += t.data[i];
        }
        return linhas.slice(0, 2);
      }, css);
      diz(`linhas ${largura} ${nome}`, r);
    }
    await page.screenshot({ path: `test-results/sonda-${largura}.png` });
  }
});
