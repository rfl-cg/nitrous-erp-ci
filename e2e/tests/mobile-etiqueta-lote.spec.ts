import { expect, test } from "@playwright/test";
import { somarDias, hoje } from "./datas";
import { API_BASE as base } from "./helpers/ambiente";
import { empresaPorApi } from "./helpers/api-empresa";
import { entrar } from "./helpers/empresa";
import { medirLayout } from "./helpers/layout";
import { perfil } from "./helpers/perfil";
import { TEMPO } from "./helpers/tempos";

// ETQ-01: «Etiquetar» em Estoque › Lotes imprime lote, validade e preço (promocional quando a tabela escolhida é menor que a padrão).
// Roda no computador e em todos os perfis de toque; o que muda vem de `isMobile` e da largura (via `perfil`).

test("etiqueta do lote: lote, validade, preço e promocional", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxo);
  const { email, get, post } = await empresaPorApi(request, { prefixo: "etq", empresa: "Etiqueta Lote E2E", nome: "Dono Etiqueta", base }, info);
  const loja = (await get("/lojas"))[0].id as string;
  const unidade = (await get("/unidades"))[0].id as string;
  const padrao = ((await get("/tabelas-preco")) as { id: string; padrao: boolean }[]).find((t) => t.padrao)!;
  const oferta = await post("/tabelas-preco", { nome: "Oferta E2E", lucro_pct: "0", lojas: [loja] });
  const prod = await post("/produtos", {
    nome: "Iogurte Etiqueta 170 g", unidade_id: unidade, custo: "5,00", despesas_acessorias: "0", lojas: [{ loja_id: loja, atual: "0" }],
    precos: [{ tabela_id: padrao.id, valor: "10.00" }, { tabela_id: oferta.id, valor: "8.00" }],
    controle_lote: { ativo: true, alerta_dias: 30, saida: "fefo", vencido: "bloquear", validade_obrigatoria: true },
  });
  // a lista «A vencer» filtra pelo dia do servidor (Brasília): a validade fica a 20 dias, dentro da janela de 60
  const validade = somarDias(hoje(), 20); // data-real: «A vencer» filtra pelo dia do servidor, que não segue o page.clock; o lote precisa cair na janela de 60 dias
  await post("/ajustes-estoque", { tipo: "entrada", itens: [{ item_id: prod.id, quantidade: "4", lote: "L-ETQ-1", validade }] });
  const campo = (c: string, y: number, extra: Record<string, unknown> = {}) => ({ campo: c, x: 1, y, largura: 38, altura: 5, ...extra });
  await post("/modelos-etiqueta", {
    nome: "Lote E2E",
    config: {
      padrao: "personalizado", altura_mm: 40, largura_mm: 40, pagina: "a4", colunas: 1, linhas: 1, margem_superior_mm: 0, margem_lateral_mm: 0, passo_horizontal_mm: 0, passo_vertical_mm: 0,
      fonte: "helvetica", fonte_pt: 8,
      campos: [campo("nome", 1), campo("lote", 7), campo("validade", 13), campo("preco_de", 19), campo("preco_promocional", 25), campo("valor", 31)],
    },
  });

  await entrar(page, email, { exato: true, titulo: "Dono" });

  await page.goto("/estoque/lotes");
  const abrirEtiquetar = async () => {
    if (perfil(info).celular) {
      await page.getByTestId("lote-vencer").filter({ hasText: "L-ETQ-1" }).click();
      await page.getByRole("button", { name: "Etiquetar lote" }).click();
    } else {
      await page.getByRole("button", { name: /Etiquetar o lote L-ETQ-1/ }).click();
    }
  };
  await abrirEtiquetar();
  const dialogo = page.getByRole("dialog", { name: "Etiquetar lote" });
  await expect(dialogo.getByLabel("Quantidade de etiquetas")).toHaveValue("4");
  const problemas = await medirLayout(page, {});
  expect(perfil(info).toque ? problemas : problemas.filter((x) => x.startsWith("rolagem"))).toEqual([]);

  // captura o conteúdo da folha no lugar do diálogo de impressão
  await page.evaluate(() => {
    (window as unknown as { __folha: string }).__folha = "";
    window.print = () => {
      (window as unknown as { __folha: string }).__folha = document.querySelector(".print-area")?.textContent ?? "";
      window.dispatchEvent(new Event("afterprint"));
    };
  });
  const imprimir = async () => {
    await page.getByTestId("imprimir-etiqueta-lote").click();
    if (perfil(info).toque) await page.getByRole("dialog", { name: "Imprimir e compartilhar" }).getByRole("button", { name: "Imprimir / salvar PDF" }).click();
    await expect.poll(() => page.evaluate(() => (window as unknown as { __folha: string }).__folha)).not.toBe("");
    return page.evaluate(() => (window as unknown as { __folha: string }).__folha);
  };
  // tabela padrão: sem promocional
  const dd = validade.split("-").reverse().join("/");
  let folha = await imprimir();
  expect(folha).toContain("Lote L-ETQ-1");
  expect(folha).toContain(`Val. ${dd}`);
  expect(folha).toMatch(/R\$\s*10,00/);
  expect(folha).not.toMatch(/8,00/);

  // tabela de oferta: valor 8,00 promocional, 10,00 riscado
  await page.evaluate(() => ((window as unknown as { __folha: string }).__folha = ""));
  await abrirEtiquetar();
  await page.getByRole("dialog", { name: "Etiquetar lote" }).getByLabel("Tabela de preço").selectOption({ label: "Oferta E2E" }).catch(async () => {
    await page.getByRole("dialog", { name: "Etiquetar lote" }).getByLabel("Tabela de preço").click();
    await page.getByRole("option", { name: "Oferta E2E" }).click();
  });
  await expect(page.getByTestId("imprimir-etiqueta-lote")).toBeEnabled();
  folha = await imprimir();
  expect(folha).toMatch(/R\$\s*8,00/);
  expect(folha).toMatch(/R\$\s*10,00/);
});
