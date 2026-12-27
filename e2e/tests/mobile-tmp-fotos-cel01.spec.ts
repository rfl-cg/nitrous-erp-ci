import { expect, test, type Page, type TestInfo } from "@playwright/test";
import { cadastrarEmpresa, emailsUnicos, entrar, SENHA } from "./helpers/empresa";
import { aplicarTema, TEMAS } from "./helpers/layout";
import { abrirMenuNoToque, barraCelular, entrarNoModulo } from "./helpers/navegacao";
import { contextoDoPerfil, perfil } from "./helpers/perfil";
import { TEMPO } from "./helpers/tempos";
import { assentar, semEsqueleto } from "./helpers/esperas";

// Temporário (CEL-01): fotos da casca do celular em 390 e 360, claro e escuro. Falha no fim só para o relatório subir.
const GRUPOS = {
  vendedor: ["vendas.orcamentos.ver", "vendas.orcamentos.criar", "vendas.vendas.ver", "vendas.vendas.criar", "cadastros.clientes.ver", "cadastros.clientes.criar", "itens.produtos.ver", "rotas.visitar"],
  financeiro: ["financeiro.pagar.ver", "financeiro.pagar.criar", "financeiro.receber.ver", "financeiro.receber.criar", "cadastros.clientes.ver"],
  estoque: ["itens.produtos.ver", "estoque.contagens.ver", "estoque.contagens.contar", "estoque.ajustes.criar"],
  entregador: ["vendas.entregas.ver", "vendas.entregas.editar", "agenda.ver", "itens.produtos.ver", "cadastros.clientes.ver"],
} as const;

async function foto(p: Page, info: TestInfo, nome: string) {
  for (const tema of TEMAS) {
    await aplicarTema(p, tema);
    await assentar(p);
    await info.attach(`${nome}-${tema}`, { body: await p.screenshot(), contentType: "image/png" });
  }
  await aplicarTema(p, "light");
}

const MODULOS = ["Início", "Hoje", "Vendas", "Clientes", "Vender", "Pedidos", "Novo", "A pagar", "A receber", "Produtos", "Ler código", "Contagens", "Entregas", "Menu", "Cadastros", "Itens", "Estoque", "Financeiro", "Fiscal", "Marketing", "Relatórios", "Configurações", "Integrações", "Agenda", "Canais de venda"];

/** Letra em 200% na barra (o tamanho calculado dobrado): foto e os rótulos que ficam cortados. */
async function letraGrande(p: Page, info: TestInfo, nome: string) {
  await p.evaluate(() => {
    const els = [...document.querySelectorAll<HTMLElement>(".cs-base .cel-barra *")];
    const tam = els.map((e) => parseFloat(getComputedStyle(e).fontSize));
    els.forEach((e, i) => (e.style.fontSize = `${tam[i] * 2}px`));
  });
  await assentar(p);
  const lidos = await p.evaluate((rotulos) => {
    const nomes = [...document.querySelectorAll<HTMLElement>(".cs-base .cel-lugar-nome")];
    const cortado = (e: HTMLElement) => e.scrollWidth > e.clientWidth + 1 || e.scrollHeight > e.clientHeight + 1;
    const barra = nomes.map((e) => `${e.textContent}${cortado(e) ? "[cortado]" : ""}`);
    const alvo = nomes[1];
    const antes = alvo.textContent;
    const todos = rotulos.filter((r) => { alvo.textContent = r; return cortado(alvo); });
    alvo.textContent = antes;
    return { barra, todos, lugares: nomes.length, altura: Math.round(document.querySelector(".cs-base .cel-barra")!.getBoundingClientRect().height) };
  }, MODULOS);
  console.log(`LETRA200|${info.project.name}|${nome}|lugares=${lidos.lugares}|altura=${lidos.altura}|barra=${lidos.barra.join(";")}|cortados no 2º lugar=${lidos.todos.join(";")}`);
  await info.attach(`${nome}-letra200`, { body: await p.screenshot(), contentType: "image/png" });
}

test("fotos", async ({ browser }, info) => {
  test.skip(!perfil(info).celular, "só celular");
  test.setTimeout(TEMPO.outro(900_000));
  const gerar = emailsUnicos("fotos", info);
  const ctx = await contextoDoPerfil(browser, info);
  const page = await ctx.newPage();
  const admin = gerar("admin");
  await cadastrarEmpresa(page, "Comércio de Materiais de Construção e Ferragens Vale Verde", admin, { nome: "Maria Aparecida dos Santos Albuquerque", titulo: "Maria" });
  const login = await page.request.post("/v1/auth/login", { data: { email: admin, senha: SENHA } });
  const h = { Authorization: `Bearer ${(await login.json()).access_token}` };
  const loja = (await (await page.request.get("/v1/lojas", { headers: h })).json())[0].id;
  await page.request.post("/v1/lojas", { headers: h, data: { nome: "Filial Centro" } });
  await page.request.post("/v1/clientes", { headers: h, data: { tipo_pessoa: "PF", nome: "Construtora Horizonte" } });
  await page.request.post("/v1/produtos", { headers: h, data: { nome: "Cimento CP II 50 kg", custo: "20,00", lojas: [{ loja_id: loja, atual: "40" }] } });
  const emails: Record<string, string> = {};
  for (const [id, permissoes] of Object.entries(GRUPOS)) {
    emails[id] = gerar(id);
    const grupo = await (await page.request.post("/v1/grupos-acesso", { headers: h, data: { nome: `Fotos ${id}`, permissoes } })).json();
    await page.request.post("/v1/funcionarios", { headers: h, data: { nome: `Pessoa ${id}`, email: emails[id], lojas: [loja], acesso: { permitir: true, grupo_id: grupo.id, senha: SENHA } } });
  }
  await entrar(page, admin, { aguardarSaida: true });
  const n = (x: string) => `${x}-${page.viewportSize()!.width}`;
  const h1 = () => expect(page.locator("main h1").first()).toBeVisible();

  await page.goto("/"); await h1(); await semEsqueleto(page); await assentar(page);
  await foto(page, info, n("01-inicio-dono"));
  await letraGrande(page, info, n("20-barra-dono"));
  await page.goto("/"); await h1(); await semEsqueleto(page); await assentar(page);
  await abrirMenuNoToque(page);
  await foto(page, info, n("02-menu"));
  await entrarNoModulo(page, "financeiro", "Financeiro");
  await foto(page, info, n("03-menu-financeiro"));
  await page.getByTestId("modulo-celular").getByRole("button", { name: "Voltar" }).tap();
  await page.getByTestId("menu-conta").tap();
  await expect(page.getByTestId("conta-celular")).toBeVisible();
  await assentar(page);
  await semEsqueleto(page);
  await expect(page.getByTestId("conta-loja")).toBeVisible();
  await foto(page, info, n("04-conta"));
  await page.evaluate(() => {
    const els = [...document.querySelectorAll<HTMLElement>("[data-testid=conta-celular] *")];
    const tam = els.map((e) => parseFloat(getComputedStyle(e).fontSize));
    els.forEach((e, i) => (e.style.fontSize = `${tam[i] * 2}px`));
  });
  await foto(page, info, n("04b-conta-200"));
  await page.getByText("Sair da conta", { exact: true }).scrollIntoViewIfNeeded();
  await foto(page, info, n("04c-conta-200-fim"));
  await page.goto("/"); await h1(); await abrirMenuNoToque(page);
  await page.getByTestId("menu-conta").tap();
  await page.getByTestId("conta-loja").tap();
  await expect(page.getByRole("dialog", { name: "Trocar de loja" }).getByRole("menuitemradio").first()).toBeVisible();
  await assentar(page);
  await foto(page, info, n("05-troca-de-loja"));

  await page.goto("/"); await h1();
  await barraCelular(page).getByRole("button", { name: "Novo" }).tap();
  await expect(page.getByTestId("criar-novo")).toBeVisible();
  await assentar(page);
  await foto(page, info, n("06-criar-novo"));

  await page.goto("/"); await h1();
  await page.getByTestId("busca-global").tap();
  await foto(page, info, n("07-busca-vazia"));
  await page.getByRole("textbox", { name: "Busca global" }).fill("co");
  await expect(page.getByRole("dialog", { name: "Paleta de comandos" }).getByText("Construtora Horizonte")).toBeVisible(); await assentar(page);
  await foto(page, info, n("08-busca-resultados"));

  await page.goto("/"); await h1();
  await page.locator("header.top").getByRole("button", { name: /notifica|aviso/i }).first().tap();
  await assentar(page);
  await foto(page, info, n("09-avisos"));

  for (const [nome, rota] of [["10-vendas", "/vendas"], ["11-clientes", "/cadastros/clientes"], ["12-contas-a-pagar", "/financeiro/contas-a-pagar"], ["13-produtos", "/itens/produtos"], ["14-nova-venda", "/vendas/novo"]] as const) {
    await page.goto(rota); await h1(); await semEsqueleto(page); await assentar(page);
    await foto(page, info, n(nome));
  }

  for (const quem of Object.keys(GRUPOS)) {
    const c2 = await contextoDoPerfil(browser, info);
    const p2 = await c2.newPage();
    await entrar(p2, emails[quem], { aguardarSaida: true });
    await expect(barraCelular(p2)).toBeVisible();
    await semEsqueleto(p2); await assentar(p2);
    await foto(p2, info, n(`20-barra-${quem}`));
    await letraGrande(p2, info, n(`20-barra-${quem}`));
    if (quem === "vendedor") {
      await p2.goto("/campo/hoje"); await expect(barraCelular(p2)).toBeVisible(); await semEsqueleto(p2); await assentar(p2);
      await foto(p2, info, n("21-vendedor-hoje"));
      await p2.goto("/campo"); await expect(barraCelular(p2)).toBeVisible(); await semEsqueleto(p2); await assentar(p2);
      await p2.getByTestId("campo-produto").first().getByRole("button", { name: /^Adicionar/ }).tap();
      await expect(p2.getByTestId("campo-barra-pedido")).toBeVisible();
      await foto(p2, info, n("22-vendedor-catalogo-com-pedido"));
      await abrirMenuNoToque(p2);
      await foto(p2, info, n("23-vendedor-menu"));
    }
    await c2.close();
  }
  await ctx.close();
});

test("relatório", async ({}, info) => {
  test.skip(!perfil(info).celular, "só celular");
  expect("fotos prontas", "falha de propósito para o relatório subir").toBe("");
});
