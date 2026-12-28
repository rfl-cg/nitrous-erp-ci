// QUAL-39: a sessão do portal do contador (conta de 8 h) só acaba quando acaba de verdade. Uma oscilação (rede caída ou erro 500 ao
// renovar o token da empresa) NÃO desloga: a tela mostra «Tentar de novo» e a sessão segue gravada. O 401 de verdade (a conta venceu)
// leva à entrada e apaga a sessão, como sempre. Computador e perfis de toque (a regra vem de `perfil(info)`, nunca do nome do perfil).
import { expect, test, type Page } from "@playwright/test";
import { empresaPorApi } from "./helpers/api-empresa";
import { convidarEAceitarContador } from "./helpers/contador";
import { SENHA } from "./helpers/empresa";
import { falharEmOrdem, respostaProblema } from "./helpers/falhar-rota";
import { conferirAlturaDeToque, verificaNaTela } from "./helpers/layout";
import { perfil } from "./helpers/perfil";
import { API_BASE as base } from "./helpers/ambiente";
import { TEMPO } from "./helpers/tempos";

const CHAVE_CONTA = "nitrous.contador.conta";
const SESSAO = /\/v1\/contador\/empresas\/[0-9a-f-]{36}\/sessao(\?|$)/;
const RESUMO = /\/v1\/contador\/resumo(\?|$)/;
const NAO_AUTORIZADO = { status: 401, title: "Unauthorized" };
const sessaoGravada = (p: Page) => p.evaluate((k) => sessionStorage.getItem(k), CHAVE_CONTA);

test("portal do contador: oscilação ao renovar não desloga; só o 401 de verdade leva à entrada", async ({ page, request, browser }, info) => {
  test.setTimeout(TEMPO.varredura);
  const { toque } = perfil(info);
  const sufixo = `${Date.now().toString(36)}${info.project.name.replace(/\W/g, "")}`;
  const { email } = await empresaPorApi(request, { prefixo: "ctsessao", empresa: `Contador Sessao ${sufixo}`, nome: "Dono Contador Sessao", base }, info);
  const { ct, ctx, tenantId } = await convidarEAceitarContador(page, request, browser, info, { email, senha: SENHA, emailContador: `ct.sessao.${sufixo}@nitrous.test` });
  try {
    const empresa = `/contador/empresa/${tenantId}`;
    const erro = ct.getByRole("alert").filter({ hasText: "Não foi possível carregar a empresa" });
    const conta = await sessaoGravada(ct);
    expect(conta, "a carteira já gravou a sessão da conta").toBeTruthy();

    // (2) o resumo vence (401) e a renovação cai por 500: fica no portal, com o erro e «Tentar de novo»; a sessão continua gravada
    await test.step("renovação com erro 500: não desloga e mostra «Tentar de novo»", async () => {
      const resumo = await falharEmOrdem(ct, RESUMO, [NAO_AUTORIZADO]); // 1.ª leitura vence; as seguintes são de verdade
      const sessao = await falharEmOrdem(ct, SESSAO, ["real", 500], "POST"); // abre a empresa; a renovação cai
      await ct.goto(empresa);
      await expect(erro).toBeVisible();
      await expect(ct).toHaveURL(new RegExp(`${empresa}$`));
      expect(await sessaoGravada(ct), "uma oscilação não apaga a sessão da conta").toBe(conta);
      await expect(ct.getByTestId("aba-arquivos")).toHaveCount(0);
      await expect(ct.getByText("não está mais na sua carteira")).toHaveCount(0);
      const tentar = erro.getByRole("button", { name: "Tentar novamente" });
      await verificaNaTela(erro, "erro ao renovar a sessão da empresa");
      if (toque) conferirAlturaDeToque((await tentar.boundingBox())?.height ?? 0);

      // (3) com a API de volta, «Tentar de novo» carrega a empresa
      await tentar.click();
      await expect(ct.getByTestId("aba-arquivos")).toBeVisible();
      await expect(erro).toHaveCount(0);
      expect(await sessaoGravada(ct)).toBe(conta);
      expect(resumo.chamadas()).toBeGreaterThanOrEqual(2);
      expect(sessao.chamadas()).toBeGreaterThanOrEqual(2); // a abertura e a renovação que caiu
      await resumo.parar();
      await sessao.parar();
    });

    // (1) a sessão da conta venceu de verdade: resumo e sessão da empresa respondem 401 (a renovação também) e a tela vai à entrada
    await test.step("conta vencida (401 na renovação): volta para a entrada e apaga a sessão", async () => {
      await falharEmOrdem(ct, RESUMO, [NAO_AUTORIZADO, NAO_AUTORIZADO]);
      await falharEmOrdem(ct, SESSAO, ["real", NAO_AUTORIZADO], "POST");
      await ct.goto(empresa);
      await expect(ct).toHaveURL(/\/contador\/entrar$/);
      expect(await sessaoGravada(ct), "o 401 de verdade apaga a sessão").toBeNull();
    });

    // o mesmo 401, agora já ao abrir a empresa (a conta venceu antes de abrir): também vai à entrada
    await test.step("conta vencida (401 ao abrir a empresa): volta para a entrada e apaga a sessão", async () => {
      await ct.unrouteAll();
      await ct.evaluate(([k, v]) => sessionStorage.setItem(k, v ?? ""), [CHAVE_CONTA, conta] as const); // a conta ainda vale no servidor; só a sessão foi apagada acima
      await ct.route(SESSAO, (route) => route.fulfill(respostaProblema(401, "Unauthorized")));
      await ct.route(RESUMO, (route) => route.fulfill(respostaProblema(401, "Unauthorized")));
      await ct.goto(empresa);
      await expect(ct).toHaveURL(/\/contador\/entrar$/);
      expect(await sessaoGravada(ct)).toBeNull();
    });
  } finally {
    await ctx.close();
  }
});
