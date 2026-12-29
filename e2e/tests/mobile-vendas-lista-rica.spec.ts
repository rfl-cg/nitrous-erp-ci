import { expect, test } from "@playwright/test";
import { hoje } from "./datas";
import { empresaPorApi } from "./helpers/api-empresa";
import { fotografar } from "./helpers/capturas";
import { entrar } from "./helpers/empresa";
import { conferirAlturaDeToque, semRolagemLateral } from "./helpers/layout";
import { perfil } from "./helpers/perfil";
import { fazerDepois } from "./helpers/primeiro-acesso";
import { TEMPO } from "./helpers/tempos";
import { centro, dedo } from "./helpers/toque";
import { acaoDaLista } from "./helpers/pedido-celular";

// Lista rica de orçamentos e vendas (V-07): colunas novas no seletor, desligadas por padrão, e a prévia rápida.
// Roda no computador e em todos os perfis de toque (mobile-*.spec.ts).

const run = Date.now().toString(36);

test("lista rica: colunas opcionais e prévia rápida", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const p = perfil(info);
  const sufixo = `${run}.${info.project.name}`;
  const { email, get, post } = await empresaPorApi(request, { prefixo: "lista.rica", empresa: `Lista Rica ${sufixo}`, nome: "Dono Lista" }, info);
  const loja = (await get("/lojas"))[0].id as string;
  const cliente = (await post("/clientes", { tipo_pessoa: "PJ", nome: "Mercado Serra", razao_social: "Comercial Serra Ltda", email: `cliente.${sufixo}@nitrous.test` })).id as string;
  const itens: { item_id: string; quantidade: string }[] = [];
  for (const nome of ["Arroz", "Feijão", "Óleo", "Sal", "Açúcar", "Café", "Farinha"]) {
    const produto = await post("/produtos", { nome: `${nome} ${run}`, custo: "10,00", lojas: [{ loja_id: loja, atual: "20" }] });
    itens.push({ item_id: produto.id, quantidade: "1" });
  }
  await post("/orcamentos", { cliente_id: cliente, data: hoje(), itens }); // data-real: a lista abre no mês corrente
  const numero = (await post("/vendas", { cliente_id: cliente, data: hoje(), itens })).numero_venda as number; // data-real: a lista abre no mês corrente

  await entrar(page, email, { aguardarSaida: true });
  await fazerDepois(page);

  const linha = page.getByTestId("linha-venda").first();
  const botaoColunas = page.getByRole("button", { name: "Colunas", exact: true });
  const seletor = page.getByTestId("seletor-colunas");
  const previa = page.getByTestId("previa-rapida");
  const novas = ["Pagamento", "Separação / entrega", "Origem", "Itens", "Margem %", "Última atividade"];

  // ---- A lista de hoje não muda: colunas novas desligadas ----
  await page.goto("/vendas");
  await expect(linha).toBeVisible();
  for (const nome of novas) await expect(page.getByRole("columnheader", { name: nome })).toHaveCount(0);
  if (p.celular) {
    // no celular as colunas novas ficam na prévia; «Informações da lista» liga o que a linha pode mostrar a mais
    await acaoDaLista(page, info, "", "Informações da lista");
    await expect(page.getByRole("group", { name: "Informações da lista" }).getByRole("button")).toHaveText(["NF-e", "Entrega", "Loja"]);
    await page.keyboard.press("Escape");
    await expect(linha).not.toContainText("Presencial");
  } else {
    await botaoColunas.click();
    await expect(seletor.getByText("Colunas atuais")).toBeVisible();
    await expect(seletor.getByText("Colunas novas")).toBeVisible();
    await expect(seletor.getByLabel(/Pagamento/)).not.toBeChecked();
    await expect(seletor.getByLabel(/Validade/)).toHaveCount(0); // só em Orçamentos
    await expect(seletor.getByLabel(/Margem/)).toBeEnabled(); // o dono tem a permissão de custo

    // ---- Liga as novas ----
    for (const nome of [/Pagamento/, /Separação/, /Origem/, /Itens/, /Margem/, /Última atividade/]) await seletor.getByLabel(nome).check();
    if (p.toque) for (const caixa of await seletor.locator("label.it").all()) conferirAlturaDeToque((await caixa.boundingBox())!.height); // alvo de 44 px
    await fotografar(page, "seletor", info, "lista-rica");
    await page.keyboard.press("Escape");
    await expect(seletor).toHaveCount(0);
    await expect(linha).toContainText("Presencial");
    await expect(linha).toContainText("Criado");
    if (!p.toque) for (const nome of novas) await expect(page.getByRole("columnheader", { name: nome })).toBeVisible();
    await semRolagemLateral(page, { repetir: true });
    await fotografar(page, "colunas-novas", info, "lista-rica");
    await botaoColunas.click();
    await page.getByTestId("restaurar-colunas").click();
    await expect(seletor.getByLabel(/Pagamento/)).not.toBeChecked();
    await page.keyboard.press("Escape");

    // ---- Orçamentos: a validade só existe aqui ----
    await page.goto("/orcamentos");
    await botaoColunas.click();
    await expect(seletor.getByLabel(/Pagamento/)).toHaveCount(0);
    await expect(seletor.getByLabel(/Validade/)).not.toBeChecked();
    await page.keyboard.press("Escape");
  }

  // ---- Prévia rápida ----
  await page.goto("/vendas");
  await expect(linha).toBeVisible();
  const gatilho = page.getByTestId(`previa-gatilho-${numero}`);
  const fecha = async () => {
    await page.keyboard.press("Escape");
    await expect(previa).toHaveCount(0);
  };
  const confere = async () => {
    await expect(previa).toContainText("e mais 2 itens"); // 7 itens: cinco e mais dois
    await expect(previa).toContainText("Pagamento");
    await expect(previa.locator(".qp-itens li").first()).toContainText(/Quantidade\s*1(?![\d.,])/); // quantidade sem zeros sobrando («1.000» se lê mil)
  };
  if (p.toque) {
    // pelo olho (o celular não tem o botão: a prévia abre segurando a linha)
    if (!p.celular) {
      await page.getByRole("button", { name: `Prévia rápida do nº ${numero}` }).click();
      await confere();
      await fotografar(page, "previa", info, "lista-rica");
      await semRolagemLateral(page, { repetir: true });
      await fecha();
    }
    // segurando o dedo (o cartão no celular, o número no tablet): abre a prévia e o fim do gesto não abre a venda
    const t = await dedo(page, await centro(p.celular ? linha.getByText("Comercial Serra Ltda") : gatilho));
    await t.inicio();
    await expect(previa).toBeVisible();
    await t.solta();
    await t.fecha();
    await confere();
    if (p.celular) {
      await fotografar(page, "previa", info, "lista-rica");
      await semRolagemLateral(page, { repetir: true });
    }
    await expect(page).toHaveURL(/\/vendas$/);
    await fecha();
    // o toque curto no número continua abrindo a venda
    await (p.celular ? linha.getByRole("link") : gatilho.getByRole("link")).tap(); // no celular a linha toda abre a venda
  } else {
    await gatilho.hover();
    await gatilho.hover({ position: { x: 2, y: 4 } }); // o mouse de verdade se mexe em cima do número: não cancela a prévia
    await confere();
    await fotografar(page, "previa", info, "lista-rica");
    await fecha();
    await gatilho.getByRole("link").focus();
    await page.keyboard.press("Space");
    await confere();
    await fecha();
    await expect(gatilho.getByRole("link")).toBeFocused();
    // com o tamanho da tela em 150% (A-01) o cartão continua ao lado do número e dentro da janela
    await page.setViewportSize({ width: 1920, height: 1080 });
    for (let i = 0; i < 3; i++) await page.keyboard.press("Alt+Equal");
    await expect(page.locator("html")).toHaveAttribute("data-zoom", "150");
    await gatilho.hover();
    await confere();
    await expect
      .poll(async () => {
        const [n, c] = [(await gatilho.boundingBox())!, (await previa.boundingBox())!];
        return Math.abs(c.x - n.x - 56 * 1.5) < 20 && c.y >= 0 && c.y + c.height <= 1081;
      })
      .toBe(true);
    await fecha();
    await page.keyboard.press("Alt+0");
    await expect(page.locator("html")).not.toHaveAttribute("data-zoom", /.+/);
    await gatilho.getByRole("link").click(); // clicar no número continua abrindo a venda
  }
  await expect(page).toHaveURL(/\/vendas\/[0-9a-f-]+$/);
});
