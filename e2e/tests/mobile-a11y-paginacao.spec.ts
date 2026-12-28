import { expect, test } from "@playwright/test";
import { apiLogada, cadastrarEmpresa, emailUnico } from "./helpers/empresa";
import { perfil } from "./helpers/perfil";
import { TEMPO } from "./helpers/tempos";

// A11Y-22: o rodapé de paginação (`RodapePaginacao`, ui/Paginacao.tsx) é um marco de navegação com nome («Paginação de clientes») e a
// contagem é uma região `status`, então a troca de página é lida («21–40 de 25 clientes»). O rodapé fica fora da tabela e dos cartões:
// é o mesmo no computador, no tablet e no celular (botões de ícone «Próxima página»). Nada aqui depende do nome do perfil.
// CEL-04: no celular a lista de clientes é a de agenda, sem páginas; lá o rodapé é conferido na lista de produtos.
// O arquivo se chama `mobile-…` para rodar também nos perfis de toque.

const TOTAL = 25; // mais que a página padrão de 20

test("o rodapé da lista é um marco «Paginação de …» e a troca de página é anunciada", async ({ page }, info) => {
  test.setTimeout(TEMPO.fluxoLongo);
  const email = emailUnico("a11y.pagina", info);
  await cadastrarEmpresa(page, "Paginação A11Y", email, { nome: "Admin Paginação" });
  const { get, post } = await apiLogada(page.request, email);
  const { celular } = perfil(info);
  const plural = celular ? "produtos" : "clientes";
  const loja = ((await get("/lojas")) as { id: string }[])[0].id;
  const criar = (n: string) =>
    celular ? post("/produtos", { nome: `Produto Pagina ${n}`, custo: "10,00", lojas: [{ loja_id: loja, atual: "1" }] }) : post("/clientes", { tipo_pessoa: "PF", nome: `Cliente Pagina ${n}` });
  for (let ini = 0; ini < TOTAL; ini += 5) {
    await Promise.all(Array.from({ length: 5 }, (_, k) => criar(String(ini + k + 1).padStart(2, "0"))));
  }

  await page.goto(celular ? "/itens/produtos" : "/cadastros/clientes");
  const marco = page.getByRole("navigation", { name: `Paginação de ${plural}`, exact: true });
  await expect(marco).toBeVisible();
  const contagem = marco.getByRole("status");
  await expect(contagem).toContainText(`1–20 de ${TOTAL} ${plural}`);

  await marco.getByRole("button", { name: "Próxima página" }).click();
  await expect(page.getByRole("status").filter({ hasText: `21–${TOTAL} de ${TOTAL} ${plural}` })).toBeVisible();
  await expect(contagem).toHaveAttribute("aria-live", "polite");
  await expect(contagem).toHaveAttribute("aria-atomic", "true");
  await expect(marco.getByRole("button", { name: "Próxima página" })).toBeDisabled();
});
