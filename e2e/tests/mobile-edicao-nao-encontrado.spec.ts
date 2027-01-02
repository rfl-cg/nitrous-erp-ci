// UX-30: abrir a edição de um produto, de um funcionário e de um cliente com um id que não existe (404: link velho ou cadastro de outra
// empresa) mostra «… não encontrado» com «Voltar» para a lista, nunca o Spinner sem fim nem o formulário vazio com «Salvar»; com a API
// fora do ar (falha que não é 404) continua o erro com «Tentar de novo». Computador e os perfis de toque (a regra vem de `perfil(info)`,
// nunca do nome do perfil).
import { randomUUID } from "node:crypto";
import { expect, test, type Page } from "@playwright/test";
import { cadastrarEmpresa } from "./helpers/empresa";
import { falharLista } from "./helpers/falhar-rota";
import { conferirAlturaDeToque, verificaLayout, verificaNaTela } from "./helpers/layout";
import { perfil } from "./helpers/perfil";
import { TEMPO } from "./helpers/tempos";

type Caso = { nome: string; url: (id: string) => string; api: RegExp; titulo: string; lista: RegExp; erro: string; campo: (p: Page) => ReturnType<Page["getByTestId"]> };

const CASOS: Caso[] = [
  { nome: "produto", url: (id) => `/itens/produtos/${id}/editar`, api: /\/v1\/produtos\/[0-9a-f-]{36}(\?|$)/, titulo: "Produto não encontrado", lista: /\/itens\/produtos$/, erro: "Não foi possível carregar o cadastro do produto", campo: (p) => p.getByTestId("nome") },
  { nome: "funcionário", url: (id) => `/cadastros/funcionarios/${id}`, api: /\/v1\/funcionarios\/[0-9a-f-]{36}(\?|$)/, titulo: "Funcionário não encontrado", lista: /\/cadastros\/funcionarios$/, erro: "Não foi possível carregar o cadastro do funcionário", campo: (p) => p.getByTestId("func-nome") },
  { nome: "cliente", url: (id) => `/cadastros/clientes/${id}/editar`, api: /\/v1\/clientes\/[0-9a-f-]{36}(\?|$)/, titulo: "Cliente não encontrado", lista: /\/cadastros\/clientes$/, erro: "Não foi possível carregar o cadastro do cliente", campo: (p) => p.getByTestId("nome").first() },
];

test("editar cadastro que não existe mostra «não encontrado» com «Voltar»; falha de rede segue com «Tentar de novo»", async ({ page }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const { toque } = perfil(info);
  await cadastrarEmpresa(page, "Edicao 404", `edicao404.${info.project.name}.${Date.now()}@nitrous.test`);

  for (const c of CASOS) {
    await test.step(`${c.nome}: 404 vira «não encontrado» e «Voltar» leva à lista`, async () => {
      await page.goto(c.url(randomUUID()));
      const vazio = page.locator(".empty-state").filter({ hasText: c.titulo });
      await expect(vazio).toBeVisible();
      // nunca o formulário (nem o «Salvar») de um cadastro que não existe, nem o erro de falha
      await expect(c.campo(page)).toHaveCount(0);
      await expect(page.getByRole("button", { name: /^Salvar/ })).toHaveCount(0);
      await expect(page.getByRole("alert").filter({ hasText: "Não foi possível carregar" })).toHaveCount(0);
      await verificaNaTela(vazio, `não encontrado de ${c.nome}`);
      const voltar = vazio.getByRole("link", { name: "Voltar" });
      if (toque) {
        conferirAlturaDeToque((await voltar.boundingBox())?.height ?? 0);
        await verificaLayout(page, { conteudo: ".empty-state" });
      }
      await voltar.click();
      await expect(page).toHaveURL(c.lista);
    });

    await test.step(`${c.nome}: sem rede (não é 404) segue o erro com «Tentar de novo»`, async () => {
      // roteiro:erro-lista:ok edição sem rede: a tela é de editar, não a lista; o alerta e o alvo são os do cadastro
      const f = await falharLista(page, c.api, 99, "rede"); // 99: o query-client repete o erro de rede uma vez
      await page.goto(c.url(randomUUID()));
      const erro = page.getByRole("alert").filter({ hasText: c.erro });
      await expect(erro).toBeVisible();
      await expect(page.locator(".empty-state").filter({ hasText: c.titulo })).toHaveCount(0);
      await expect(erro.getByRole("button", { name: "Tentar novamente" })).toBeVisible();
      await f.parar();
    });
  }
});
