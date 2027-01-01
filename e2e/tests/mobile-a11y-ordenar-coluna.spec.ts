import { expect, test, type Page } from "@playwright/test";
import { apiLogada, cadastrarEmpresa, emailUnico } from "./helpers/empresa";
import { perfil } from "./helpers/perfil";
import { TEMPO } from "./helpers/tempos";

// A11Y-20: o título da coluna ordenável é um <button> dentro do <th aria-sort> (ui/ui.tsx, ThOrdenavel): o Tab alcança, Enter e Espaço
// ordenam e o leitor de tela anuncia o sentido. Roda no computador e nos perfis de toque; o perfil vem do toque e da janela, não do nome do projeto.
// No celular (< 768 px) a lista vira cartões e não há cabeçalho de coluna: o teste confere que os cartões aparecem e que não sobra <th> clicável.

async function ordenaPorTeclado(page: Page, coluna: string, primeira: () => Promise<string>, nomes: { primeiro: string; ultimo: string }) {
  const cabecalho = page.getByRole("columnheader", { name: coluna, exact: true });
  const botao = cabecalho.getByRole("button", { name: coluna, exact: true });
  await expect(cabecalho).toHaveAttribute("aria-sort", "ascending"); // a ordem inicial é por nome, crescente
  await expect.poll(primeira).toContain(nomes.primeiro);

  // Tab desde a caixa «Selecionar todos» (a célula anterior) cai no título, sem mouse
  await page.getByRole("checkbox", { name: "Selecionar todos" }).focus();
  await page.keyboard.press("Tab");
  await expect(botao).toBeFocused();

  await page.keyboard.press("Enter");
  await expect(cabecalho).toHaveAttribute("aria-sort", "descending");
  await expect.poll(primeira).toContain(nomes.ultimo);
  await expect(botao).toBeFocused(); // a ordem não rouba o foco

  await page.keyboard.press("Space");
  await expect(cabecalho).toHaveAttribute("aria-sort", "ascending");
  await expect.poll(primeira).toContain(nomes.primeiro);

  // as colunas que não são a ordenada dizem «none» (ou não têm botão, as que não ordenam)
  for (const outro of await page.getByRole("columnheader").all()) {
    if ((await outro.innerText()).trim() === coluna) continue;
    expect(["none", null]).toContain(await outro.getAttribute("aria-sort"));
  }
}

test("coluna ordenável por teclado: Tab, Enter e Espaço ordenam e o aria-sort acompanha (clientes e produtos)", async ({ page }, info) => {
  test.setTimeout(TEMPO.fluxoLongo);
  const { celular } = perfil(info);
  const email = emailUnico("a11y.ordenar", info);
  await cadastrarEmpresa(page, "Ordenar Coluna A11Y", email, { nome: "Admin Ordenar" });
  const { get, post } = await apiLogada(page.request, email);
  const lojaId = ((await get("/lojas")) as { id: string }[])[0].id;
  for (const nome of ["Aaa Ordem", "Mmm Ordem", "Zzz Ordem"]) {
    await post("/clientes", { tipo_pessoa: "PF", nome });
    await post("/produtos", { nome: `${nome} Produto`, custo: "10,00", lojas: [{ loja_id: lojaId, atual: "5" }] });
  }
  const primeira = async () => (await page.locator("tbody tr").first().innerText()).trim();

  await page.goto("/cadastros/clientes");
  if (celular) {
    // CEL-04: no celular a lista de clientes é a de agenda, sem cabeçalho de coluna
    await expect(page.getByTestId("lista-celular").getByRole("link", { name: /Aaa Ordem/ })).toBeVisible();
    await expect(page.getByRole("columnheader")).toHaveCount(0);
  } else {
    await ordenaPorTeclado(page, "Nome", primeira, { primeiro: "Aaa Ordem", ultimo: "Zzz Ordem" });
  }

  await page.goto("/itens/produtos");
  if (celular) {
    await expect(page.getByTestId("produto-grupo-item").first()).toBeVisible();
    await expect(page.getByRole("columnheader")).toHaveCount(0);
  } else {
    await ordenaPorTeclado(page, "Produto", primeira, { primeiro: "Aaa Ordem Produto", ultimo: "Zzz Ordem Produto" });
  }
});
