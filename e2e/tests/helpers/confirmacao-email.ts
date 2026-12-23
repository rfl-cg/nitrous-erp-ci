import { expect, type APIRequestContext, type Page } from "@playwright/test";
import { emailsPara, textoDoEmail } from "./mailpit";

export async function codigoNoMailpit(request: APIRequestContext, email: string) {
  let codigo = "";
  await expect.poll(async () => {
    const mensagens = await emailsPara(request, email);
    for (const { ID } of mensagens) {
      const encontrado = (await textoDoEmail(request, ID)).match(/Seu código: (\d{6})/);
      if (encontrado) {
        codigo = encontrado[1];
        break;
      }
    }
    return codigo;
  }, { timeout: 20_000 }).toMatch(/^\d{6}$/);
  return codigo;
}

/** Prepara uma empresa confirmada pela API real e mantém o mesmo modo (cookie ou token) do cadastro. */
export async function cadastrarConfirmado(request: APIRequestContext, url: string, opcoes: { data: { email: string; empresa: string; nome: string; senha: string; cnpj?: string } }) {
  const cadastro = await request.post(url, opcoes);
  if (!cadastro.ok()) return cadastro;
  const sessao = await cadastro.json();
  if (!sessao.confirmacao_email) return cadastro;
  return request.post(url.replace("/auth/cadastro", "/auth/email/confirmar"), {
    headers: { Authorization: `Bearer ${sessao.access_token}` },
    data: { codigo: await codigoNoMailpit(request, opcoes.data.email) },
  });
}

/** Completa o cadastro feito pela UI antes das asserções do fluxo sob teste. */
export async function confirmarCadastroNaTela(page: Page, email: string) {
  const codigo = page.getByLabel("Código de 6 dígitos");
  // depois do código a pessoa cai na configuração («Olá»); o passo a passo antigo (pa-depois) segue valendo em /primeiro-acesso?etapa=
  const primeirosPassos = page.getByTestId("cfg-continuar").or(page.getByTestId("pa-depois"));
  await expect(codigo.or(primeirosPassos)).toBeVisible({ timeout: 30_000 });
  if (await codigo.isVisible()) {
    await codigo.fill(await codigoNoMailpit(page.request, email));
    await expect(primeirosPassos).toBeVisible({ timeout: 30_000 });
  }
}

export async function criarContaConfirmada(page: Page) {
  const email = await page.getByLabel("E-mail", { exact: true }).inputValue();
  await page.getByRole("button", { name: "Criar conta", exact: true }).click();
  await confirmarCadastroNaTela(page, email);
}
