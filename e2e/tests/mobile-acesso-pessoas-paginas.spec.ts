import { expect, test } from "@playwright/test";
import { API_BASE as base } from "./helpers/ambiente";
import { empresaPorApi } from "./helpers/api-empresa";
import { entrar } from "./helpers/empresa";
import { conferirAlturaDeToque, semRolagemLateral } from "./helpers/layout";
import { perfil } from "./helpers/perfil";

// PERM-22b: a aba «Pessoas» busca no servidor e traz as pessoas em páginas («Carregar mais»). A paginação de verdade (ordem, total,
// permissão) está no teste Go; aqui a segunda página é simulada, para não criar mais de 50 usuários.
test("aba Pessoas: busca no servidor e «Carregar mais»", async ({ page, request }, info) => {
  const { email } = await empresaPorApi(request, { prefixo: "pessoaspag", empresa: "Pessoas Pag E2E", nome: "Gestora Paginas", base }, info);
  await entrar(page, email, { exato: true, titulo: "Gestora" });
  await page.goto("/configuracoes/grupos");
  await page.getByRole("tab", { name: "Pessoas" }).click();
  const aba = page.getByTestId("acesso-pessoas");
  await expect(aba.getByTestId(`pessoa-${email}`)).toBeVisible();
  await expect(aba.getByTestId("carregar-mais")).toHaveCount(0); // cabe numa página

  const busca = page.getByTestId("pessoas-busca");
  await busca.fill("ninguém com este nome");
  await expect(aba.getByText("Nenhuma pessoa encontrada")).toBeVisible();
  await busca.fill("GESTORA PAG");
  await expect(aba.getByTestId(`pessoa-${email}`)).toBeVisible();

  const linha = (n: number) => ({ id: `00000000-0000-4000-8000-00000000000${n}`, nome: `Pessoa ${n}`, email: `pessoa${n}@nitrous.test`, ativo: true, grupo_id: "00000000-0000-4000-8000-0000000000aa", grupo: "Vendas", grupos_adicionais: 0, ajustes: 0 });
  const paginas: string[] = [];
  await page.route(/\/v1\/acesso\/pessoas\?/, async (route) => {
    const q = new URL(route.request().url()).searchParams;
    paginas.push(`${q.get("page")}/${q.get("per_page")}/${q.get("q")}`);
    await route.fulfill({ headers: { "X-Total-Count": "51" }, json: q.get("page") === "1" ? [linha(1), linha(2)] : [linha(3)] });
  });
  await busca.fill("pessoa");
  const mais = aba.getByTestId("carregar-mais");
  await expect(mais).toBeVisible();
  if (perfil(info).toque) conferirAlturaDeToque((await mais.boundingBox())!.height);
  await semRolagemLateral(page);
  await mais.click();
  await expect(aba.getByTestId("pessoa-pessoa3@nitrous.test")).toBeVisible();
  await expect(aba.getByTestId("pessoa-pessoa1@nitrous.test")).toBeVisible();
  await expect(mais).toHaveCount(0);
  expect(paginas).toEqual(["1/50/pessoa", "2/50/pessoa"]);
});
