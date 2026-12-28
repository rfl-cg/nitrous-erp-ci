import { lerDownload } from "./helpers/arquivos";
import { expect, test } from "@playwright/test";
import { cadastrarEmpresa } from "./helpers/empresa";
import { respostaProblema } from "./helpers/falhar-rota";
import { TEMPO } from "./helpers/tempos";
import { assentar } from "./helpers/esperas";
import { perfil } from "./helpers/perfil";

// ROB-29: «Exportar planilha» de Vendas lê todas as páginas (antes parava na linha 500, calado) e neutraliza a célula
// que viraria fórmula. A rota é interceptada só na leitura da exportação (per_page=500) e devolve 2 páginas de 500.

const venda = (i: number) => ({
  id: `00000000-0000-4000-8000-${String(i).padStart(12, "0")}`,
  numero: i + 1,
  cliente_nome: i === 0 ? "=1+1" : `Cliente ${i + 1}`,
  cliente_fantasia: "",
  data: "2026-12-01",
  prazo_entrega: null,
  situacao: { id: "s", nome: "Concretizada" },
  total: "10.50",
  vendedor_nome: "Vendedor",
  loja_nome: "Loja",
});

test("exportar vendas grava as 1000 linhas das 2 páginas, mais o cabeçalho", async ({ page }, info) => {
  test.setTimeout(TEMPO.fluxo);
  await cadastrarEmpresa(page, "Exportar ROB-29", `rob29.${info.project.name}.${Date.now()}@nitrous.test`);
  const paginas: number[] = [];
  await page.route(/\/v1\/vendas\?.*per_page=500/, (rota) => {
    const pagina = Number(new URL(rota.request().url()).searchParams.get("page"));
    paginas.push(pagina);
    const items = pagina <= 2 ? Array.from({ length: 500 }, (_, i) => venda((pagina - 1) * 500 + i)) : [];
    return rota.fulfill({ json: { items, total: 1000, page: pagina, per_page: 500, soma: "0.00" } });
  });
  await page.goto("/vendas");
  await expect(page.getByRole("heading", { level: 1, name: "Vendas" })).toBeVisible();
  await page.getByRole("button", { name: /^Mais ações/ }).click();
  const [dl] = await Promise.all([page.waitForEvent("download"), page.getByRole("button", { name: "Exportar planilha" }).click()]);
  expect(dl.suggestedFilename()).toBe("vendas.csv");
  const texto = await lerDownload(dl, "utf8");
  const linhas = texto.replace(/^﻿/, "").split("\r\n");
  expect(linhas).toHaveLength(1001);
  expect(linhas[0]).toBe('"Número";"Cliente";"Fantasia";"Data";"Entrega";"Situação";"Valor";"Vendedor";"Loja"');
  expect(linhas[1]).toBe(`"1";"'=1+1";"";"01/12/2026";"";"Concretizada";"10,50";"Vendedor";"Loja"`);
  expect(linhas[1000]).toContain('"1000";"Cliente 1000"');
  expect(paginas).toEqual([1, 2]);
});

// ROB-29b: enquanto exporta, o item fica «Exportando…» (aria-disabled) e um segundo toque não lê a lista de novo; a falha da
// API vira aviso de erro e o item volta ao normal. A leitura da exportação fica presa até o teste soltar e responde 500.
test("exportar vendas: ocupado ignora o segundo toque e a falha vira aviso", async ({ page }, info) => {
  test.setTimeout(TEMPO.fluxo);
  await cadastrarEmpresa(page, "Exportar ROB-29b", `rob29b.${info.project.name}.${Date.now()}@nitrous.test`);
  let leituras = 0;
  let soltar: () => void = () => {};
  const portao = new Promise<void>((r) => (soltar = r)); // segura a resposta até o segundo toque (não depende de tempo)
  await page.route(/\/v1\/vendas\?.*per_page=500/, async (rota) => {
    leituras++;
    await portao;
    return rota.fulfill(respostaProblema(500, "Erro interno", { type: null, detail: "Falha simulada na exportação." }));
  });
  await page.goto("/vendas");
  await expect(page.getByRole("heading", { level: 1, name: "Vendas" })).toBeVisible();
  const maisAcoes = page.getByRole("button", { name: /^Mais ações/ });
  await maisAcoes.click();
  await page.getByRole("button", { name: "Exportar planilha" }).click();

  await maisAcoes.click();
  const ocupado = page.getByRole("button", { name: "Exportando…" });
  // no celular o item é uma linha da folha «Mais ações», que não marca `aria-disabled` (o molde não tem esse estado)
  if (!perfil(info).celular) await expect(ocupado).toHaveAttribute("aria-disabled", "true");
  // `force`: o Playwright não clica em aria-disabled; a pessoa consegue, e o gancho é que ignora.
  await assentar(page); // no toque a folha ainda sobe, e o `force` não espera o item parar (clicava fora da tela)
  await ocupado.click({ force: true });
  soltar();

  await expect(page.locator(".toast.erro").filter({ hasText: "Falha simulada na exportação." })).toBeVisible({ timeout: 15_000 });
  expect(leituras).toBe(1);
  await maisAcoes.click();
  await expect(page.getByRole("button", { name: "Exportar planilha" })).not.toHaveAttribute("aria-disabled", "true");
  expect(leituras).toBe(1);
});
