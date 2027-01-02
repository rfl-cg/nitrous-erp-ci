import { expect, test } from "@playwright/test";
import { conferirLayout, criarDono, entrarNoConsole, irPara } from "./helpers/console";
import { TEMPO } from "./helpers/tempos";

// Console, «Domínio e certificados» (CD-30): conferência desligada (servidor real) e com dados (resposta simulada, sem domínio real).
const resposta = {
  ativo: true, falta: [], dominio: "exemplo.test", verificado_em: "2030-03-20T12:00:00Z",
  registros: [
    { tipo: "A/AAAA", nome: "subdominio-com-um-nome-bastante-longo-para-testar.exemplo.test", valores: ["192.0.2.10", "2001:db8:0000:0000:0000:0000:0000:0001"], situacao: "ok" },
    { tipo: "MX", nome: "exemplo.test", valores: [], situacao: "ausente" },
    { tipo: "NS", nome: "exemplo.test", valores: [], situacao: "sem_informacao" },
  ],
  email: [
    { chave: "spf", titulo: "SPF (servidores autorizados)", situacao: "ok", detalhe: "v=spf1 include:envio.exemplo.test -all" },
    { chave: "dmarc", titulo: "DMARC (política de recusa)", situacao: "atencao", detalhe: "v=DMARC1; p=none; rua=mailto:relatorios-de-autenticacao@exemplo.test" },
    { chave: "dkim", titulo: "DKIM (assinatura)", situacao: "ausente", detalhe: "Nenhum seletor encontrado." },
  ],
  registro: { situacao: "atencao", vence_em: "2030-04-01T00:00:00Z", dias: 12, detalhe: "" },
  certificados: [{ chave: "erp", titulo: "ERP", detalhe: "", vence_em: "2030-06-01T00:00:00Z", dias: 73 }, { chave: "console", titulo: "Console", detalhe: "" }],
};

test("sem as configurações, nenhuma consulta e a tela nomeia o que falta", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const { email, segredo } = await criarDono(page, request, info);
  await entrarNoConsole(page, email, segredo);
  await irPara(page, /Domínio e certificados/);
  await expect(page.getByText("Conferência não configurada")).toBeVisible();
  await expect(page.getByText(/NITROUS_CONSOLE_DNS/)).toBeVisible();
  await expect(page.getByText("Fonte não configurada")).toBeVisible();
  await expect(page.locator(".err-box")).toHaveCount(0);
  await conferirLayout(page, info, "dominio-desligado");
});

test("com dados: e-mail, registro, DNS e certificados", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const { email, segredo } = await criarDono(page, request, info);
  await entrarNoConsole(page, email, segredo);
  await page.route("**/v1/plataforma/dominio", (r) => r.fulfill({ json: resposta }));
  await irPara(page, /Domínio e certificados/);

  const protecao = page.getByRole("list", { name: "Proteção do e-mail do domínio" });
  await expect(protecao.getByRole("listitem")).toHaveCount(3);
  await expect(protecao).toContainText("Exige revisão");
  await expect(protecao).toContainText("Ausente");
  const dns = page.getByRole("list", { name: "Registros de DNS" });
  await expect(dns).toContainText("Nenhum registro");
  await expect(dns).toContainText("Não foi possível consultar");
  await expect(page.getByText("Faltam 12 dias")).toBeVisible();
  await expect(page.getByRole("list", { name: "Certificados" })).toContainText("Não foi possível ler o certificado");
  await conferirLayout(page, info, "dominio-com-dados");
});
