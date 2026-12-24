// ROB-83: o «Salvar» de um modal de cadastro auxiliar que falha por REDE (o fetch nem chega ao servidor, não é erro da API) diz «Sem conexão com o
// servidor…», mantém o modal aberto com o que a pessoa digitou e não grava nada. Antes, o `catch` só tratava `ApiError` e o botão voltava ao normal
// sem aviso nenhum. Três das sete telas: Canais de venda (ListaSimples), Situações de compras e Campos extras. Depois do aviso, a mesma janela
// ainda serve: com a rede de volta, o «Salvar» grava. Computador e perfis de toque, sem amarrar ao nome do perfil.
import { expect, test, type Page, type Route } from "@playwright/test";
import { cadastrarEmpresa } from "./helpers/empresa";
import { avisoDeErro } from "./helpers/aviso";
import { verificaNaTela } from "./helpers/layout";
import { TEMPO } from "./helpers/tempos";

type Caso = {
  tela: string;
  url: string;
  /** a aba, quando a tela abre em outra */
  aba?: string;
  novo: RegExp;
  campo: RegExp;
  salvar: string;
  /** o POST da lista (pathname exato) */
  api: string;
  /** o aviso de «gravou» quando a rede volta */
  ok: RegExp;
};

const CASOS: Caso[] = [
  { tela: "vendas/Auxiliares › Canais", url: "/vendas/auxiliares", aba: "Canais", novo: /^Novo canal de venda$/, campo: /^Nome do canal$/, salvar: "Salvar", api: "/v1/canais-venda", ok: /Salvo/ },
  { tela: "estoque/Auxiliares › Situações", url: "/estoque/auxiliares", novo: /^Nova situação$/, campo: /^Nome da situação$/, salvar: "Salvar situação", api: "/v1/situacoes-compra", ok: /Situação salva/ },
  { tela: "cadastros/Auxiliares › Campos extras", url: "/cadastros/auxiliares", aba: "Campos extras", novo: /^Novo campo$/, campo: /^Nome(?: \*)?$/, salvar: "Salvar campo", api: "/v1/campos-extras", ok: /Campo salvo/ },
];

/** O POST de `caminho` cai como internet desligada; os outros métodos (a lista, depois do recarregar) seguem. */
async function derrubarPost(page: Page, caminho: string) {
  const casa = (url: URL) => url.pathname === caminho;
  const tratar = (route: Route) => (route.request().method() === "POST" ? route.abort("internetdisconnected") : route.fallback());
  await page.route(casa, tratar);
  return { religar: () => page.unroute(casa, tratar) };
}

test("salvar sem rede: aviso «Sem conexão», modal aberto, nada gravado; com a rede de volta o mesmo modal grava", async ({ page }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  await cadastrarEmpresa(page, "Sem Rede Salvar", `semrede.${info.project.name}.${Date.now()}@nitrous.test`);

  for (const c of CASOS) {
    await test.step(c.tela, async () => {
      const nome = `Sem rede ${Date.now()}`;
      await page.goto(c.url);
      if (c.aba) await page.getByRole("tab", { name: c.aba, exact: true }).click();
      await page.getByRole("button", { name: c.novo }).click();
      const modal = page.getByRole("dialog");
      const campo = modal.getByRole("textbox", { name: c.campo });
      await campo.fill(nome);
      const salvar = modal.getByRole("button", { name: c.salvar, exact: true });

      const rede = await derrubarPost(page, c.api);
      await salvar.click();
      const aviso = avisoDeErro(page, "Sem conexão com o servidor");
      await expect(aviso).toBeVisible();
      await verificaNaTela(aviso, `Aviso sem conexão: ${c.tela}`);
      await expect(modal).toBeVisible();
      await expect(campo).toHaveValue(nome);
      await expect(salvar).toBeEnabled();

      // Nada foi gravado: depois de recarregar, a lista não tem o registro.
      await page.reload();
      if (c.aba) await page.getByRole("tab", { name: c.aba, exact: true }).click();
      await expect(page.getByRole("heading", { level: 1 })).toBeVisible();
      await expect(page.getByText(nome)).toHaveCount(0);

      // A rede voltou: o mesmo caminho grava.
      await rede.religar();
      await page.getByRole("button", { name: c.novo }).click();
      await campo.fill(nome);
      await salvar.click();
      await expect(page.getByRole("status").filter({ hasText: c.ok })).toBeVisible();
      await expect(modal).toBeHidden();
      await expect(page.getByText(nome)).toHaveCount(1);
    });
  }
});
