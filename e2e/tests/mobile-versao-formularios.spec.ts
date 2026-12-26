import { competenciaAtual, hoje, somarMeses } from "./datas";
import { expect, test } from "@playwright/test";
import { verificaNaTela, emTodasAsLarguras } from "./helpers/layout";
import { avisoDeErro } from "./helpers/aviso";
import { cadastrarEmpresa, clienteApi, SENHA, entrar } from "./helpers/empresa";
import { contaBancaria, formaDePagamento, planoDeContas } from "./helpers/financeiro-api";
import { TEMPO } from "./helpers/tempos";

test("duas abas editam a mesma condição de pagamento e o mesmo lançamento", async ({
  browser, baseURL, viewport, isMobile, hasTouch, deviceScaleFactor,
}) => {
  test.setTimeout(TEMPO.fluxo);
  const tamanho = viewport ?? { width: 1366, height: 768 };
  const opcoes = { baseURL, viewport: tamanho, isMobile, hasTouch, deviceScaleFactor };
  const primeira = await browser.newPage(opcoes);
  const segunda = await browser.newPage(opcoes);
  const email = `formularios.${crypto.randomUUID()}@nitrous.test`;
  try {
    await cadastrarEmpresa(primeira, "Loja Edições de Formulários", email, { nome: "Admin Formulários" });

    // o login por token (?modo=token) não troca o cookie de sessão da página, por isso fica aqui em vez de apiLogada
    const login = await primeira.request.post("/v1/auth/login?modo=token", { data: { email, senha: SENHA } });
    expect(login.ok(), await login.text()).toBeTruthy();
    const { get, post } = clienteApi(primeira.request, { Authorization: `Bearer ${(await login.json()).access_token}` }, { verificarGet: true });
    const criar = async (path: string, data: object): Promise<string> => (await post(path, data)).id;
    const condicao = await criar("/financeiro/condicoes-pagamento", {
      nome: "Condição original", parcelas: [{ base: "emissao", dias: 30, percentual: "100" }],
    });
    const [conta, boleto, aluguel] = await Promise.all([
      contaBancaria({ get }), formaDePagamento({ get }, "boleto"), planoDeContas({ get }, "despesa"),
    ]);
    const lancamento = await criar("/financeiro/contas-a-pagar", {
      descricao: "Lançamento original", valor: "100", competencia: competenciaAtual(), vencimento: somarMeses(hoje(), 1),
      plano_conta_id: aluguel,
      forma_pagamento_id: boleto,
      conta_bancaria_id: conta, pago: false,
    });

    await entrar(segunda, email, { titulo: "Admin" });

    for (const caso of [
      { rota: `/configuracoes/condicoes-pagamento/${condicao}`, campo: "condicao-nome", salvar: "salvar-condicao", original: "Condição original" },
      { rota: `/financeiro/contas-a-pagar/${lancamento}/editar`, campo: "lanc-descricao", salvar: "salvar-lancamento", original: "Lançamento original" },
    ]) {
      await Promise.all([primeira.goto(caso.rota), segunda.goto(caso.rota)]);
      for (const pagina of [primeira, segunda]) {
        await expect(pagina.getByTestId(caso.campo)).toHaveValue(caso.original);
      }

      await segunda.getByTestId(caso.campo).fill("Edição ainda aberta na segunda aba");
      await primeira.getByTestId(caso.campo).fill("Edição salva na primeira aba");
      await primeira.getByTestId(caso.salvar).click();
      await expect(primeira.getByTestId(caso.campo)).toHaveCount(0);

      await segunda.getByTestId(caso.salvar).click();
      const aviso = avisoDeErro(segunda, "Este registro mudou desde que você abriu.");
      await expect(aviso).toBeVisible();
      await expect(segunda.getByTestId(caso.campo)).toHaveValue("Edição ainda aberta na segunda aba");
      const recarregar = aviso.getByRole("button", { name: "Recarregar" });
      await emTodasAsLarguras(segunda, async () => {
        await verificaNaTela(recarregar, "Ação Recarregar");
      }, { larguras: hasTouch ? [tamanho.width] : [1366, 1920], altura: tamanho.height });
      await recarregar.click();
      await expect(segunda.getByTestId(caso.campo)).toHaveValue("Edição salva na primeira aba");
    }
  } finally {
    await Promise.all([primeira.close(), segunda.close()]);
  }
});
