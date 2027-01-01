import { expect, type APIRequestContext, type Browser, type Page, type TestInfo } from "@playwright/test";
import { emailsPara, textoDoEmail } from "./mailpit";
import { codigoTOTP } from "./totp";
import { semRolagemLateral } from "./layout";
import { entrar } from "./empresa";
import { contextoDoPerfil, perfil } from "./perfil";

export const SENHA_CONTADOR = "senha-do-contador-123";

export type DadosContador = {
  /** Conta da empresa que convida (já criada e confirmada pela API). */
  email: string;
  senha: string;
  /** E-mail do contador convidado. */
  emailContador: string;
  senhaContador?: string;
  nome?: string;
  /** Chamada com a página do contador já em «Aceitar convite» (antes de preencher), para o spec que mexe na rede dali em diante. */
  aoAbrirConvite?: (ct: Page) => Promise<unknown>;
};

/**
 * CT-01/CT-02: a empresa convida o contador pela tela (com as permissões de ação ligadas: fechar período e pendências, além das de leitura
 * que já vêm marcadas), ele abre o link do e-mail em outro navegador, aceita (senha, escritório, CNPJ, CPF) e liga a verificação em duas
 * etapas com a chave exibida. Devolve a página do contador já na «Carteira», o contexto dele (feche no `finally`) e o `tenantId` da empresa
 * (lido da resposta da carteira). `page` é a página da empresa, que fica logada. Se algo falhar no meio, o contexto do contador é fechado aqui.
 */
export async function convidarEAceitarContador(page: Page, request: APIRequestContext, browser: Browser, info: TestInfo, dados: DadosContador) {
  const senhaContador = dados.senhaContador ?? SENHA_CONTADOR;
  // ---- a empresa convida o contador pela tela ----
  await entrar(page, dados.email, { exato: true, senha: dados.senha, aguardarSaida: true });
  await page.goto("/configuracoes/contabilidade");
  await expect(page.getByRole("heading", { level: 1 })).toHaveText("Contabilidade");
  await expect(page.getByText("Sua empresa ainda não está conectada à contabilidade").first()).toBeVisible();
  await semRolagemLateral(page, { referencia: "janela", tolerancia: 1 });
  await page.getByLabel("Nome", { exact: true }).fill(dados.nome ?? "Marina Contadora");
  await page.getByLabel("E-mail").fill(dados.emailContador);
  await page.getByTestId("escopo-contab.periodo.fechar").check(); // ações pedem o aval da empresa
  await page.getByTestId("escopo-contab.pendencias").check();
  await page.getByRole("button", { name: "Enviar convite" }).click();
  // no celular o envio do convite pergunta antes (CEL-17B)
  if (perfil(info).celular) await page.getByRole("dialog", { name: "Enviar o convite?" }).getByRole("button", { name: "Enviar convite" }).click();
  await expect(page.getByTestId("contab-status")).toHaveText("Convite enviado");

  // ---- o contador abre o link do e-mail e aceita (outro navegador, outra sessão) ----
  let token = "";
  await expect.poll(async () => {
    for (const { ID } of await emailsPara(request, dados.emailContador)) {
      const m = (await textoDoEmail(request, ID)).match(/\/contador\/aceitar\?token=([A-Za-z0-9_-]+)/);
      if (m) token = m[1];
    }
    return token;
  }, { timeout: 20_000 }).not.toBe("");
  const ctx = await contextoDoPerfil(browser, info);
  try {
    const ct = await ctx.newPage();
    await ct.goto(`/contador/aceitar?token=${token}`);
    await expect(ct.getByRole("heading", { name: "Aceitar convite" })).toBeVisible();
    await semRolagemLateral(ct, { referencia: "janela", tolerancia: 1 });
    await dados.aoAbrirConvite?.(ct);
    await ct.getByLabel("Crie uma senha").fill(senhaContador);
    await ct.getByLabel("Confirme a senha").fill(senhaContador);
    await ct.getByRole("textbox", { name: /^Escritório/ }).fill("Escritório E2E");
    await ct.getByLabel("CNPJ do escritório").fill("45723174000110");
    await ct.getByLabel("CPF do contador").fill("11144477735");
    await ct.getByRole("button", { name: "Aceitar convite" }).click();

    // 2FA obrigatória: liga com a chave exibida, guarda os códigos e entra
    await expect(ct.getByRole("heading", { name: "Verificação em duas etapas" })).toBeVisible();
    const chaveTexto = (await ct.getByTestId("dfa-chave").textContent()) ?? "";
    expect(chaveTexto.replace(/\s/g, "").length).toBeGreaterThan(15);
    await ct.getByTestId("dfa-codigo").fill(codigoTOTP(chaveTexto));
    await expect(ct.getByTestId("dfa-codigos")).toBeVisible();
    await ct.getByTestId("dfa-guardei").check();
    const carteira = ct.waitForResponse((r) => r.url().includes("/contador/carteira") && r.ok());
    carteira.catch(() => {}); // se um passo abaixo falhar, o ctx.close() não vira rejeição solta escondendo o erro real
    await ct.getByRole("button", { name: "Continuar" }).click();
    await expect(ct.getByRole("heading", { name: "Carteira" })).toBeVisible();
    const tenantId = ((await (await carteira).json()).empresas?.[0]?.tenant_id ?? "") as string;
    expect(tenantId, "a carteira do contador traz a empresa que convidou").not.toBe("");
    return { ct, ctx, tenantId };
  } catch (e) {
    await ctx.close();
    throw e;
  }
}
