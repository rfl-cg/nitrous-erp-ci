import { expect, test } from "@playwright/test";
import { apiLogada, cadastrarEmpresa, emailUnico, entrar } from "./helpers/empresa";
import { assentar } from "./helpers/esperas";
import { aplicarTema } from "./helpers/layout";
import { cnpjUnico, configFiscal, configNfse } from "./helpers/nfse";
import { TEMPO } from "./helpers/tempos";

// TEMPORÁRIO (não vai para o branch): capturas para conferência visual; reprova no fim de propósito para o relatório subir.
test("capturas da lista de domínios", async ({ page, browser, baseURL }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const email = emailUnico("email.fotos", info);
  await cadastrarEmpresa(page, "Loja das Capturas", email, { nome: "Dona das Capturas", titulo: "Dona" });
  const { put, post } = await apiLogada(page.request, email);
  await put("/fiscal/config", configFiscal("Loja das Capturas Ltda", "Loja das Capturas", cnpjUnico()));
  await put("/fiscal/nfse/config", configNfse());
  const nota = await post("/fiscal/nfse", { descricao: "Consultoria em sistemas", codigo_tributacao: "010101", valor_servicos: "800.00", aliquota_iss: "2.00", tomador: { documento: "11444777000161", nome: "Comercial Serra Ltda" } });
  await post(`/fiscal/nfse/${nota.id}/emitir`, {});
  for (const [w, h, toque] of [[1366, 768, false], [820, 1180, true], [390, 844, true], [360, 740, true]] as const) {
    const contexto = await browser.newContext({ baseURL, viewport: { width: w, height: h }, hasTouch: toque, isMobile: toque && w < 1000, locale: "pt-BR" });
    const pg = await contexto.newPage();
    const foto = async (nome: string) => {
      for (const tema of ["light", "dark"] as const) {
        await aplicarTema(pg, tema);
        await assentar(pg);
        await info.attach(`${w}-${tema}-${nome}`, { body: await pg.screenshot({ type: "jpeg", quality: 72, scale: "css" }), contentType: "image/jpeg" });
      }
    };
    const lista = pg.getByRole("listbox", { name: "Domínios sugeridos" });
    await entrar(pg, email, { aguardarSaida: true });
    await pg.goto("/cadastros/clientes/novo?completo=1");
    const campo = pg.getByLabel("E-mail", { exact: true }).first();
    await campo.scrollIntoViewIfNeeded();
    await campo.fill("cliente@");
    await expect(lista).toBeVisible();
    await foto("cliente-lista");
    await campo.fill("");
    await campo.evaluate((el) => {
      for (let n: Element = el.closest(".f")!; n.parentElement && !n.matches(".page, main"); n = n.parentElement) {
        for (let s = n.nextElementSibling; s; s = s.nextElementSibling) {
          if (!s.matches(".savebar") && !s.querySelector(".savebar")) (s as HTMLElement).style.display = "none";
        }
      }
    });
    await pg.evaluate(() => window.scrollTo(0, document.documentElement.scrollHeight));
    await campo.fill("cliente@");
    await expect(lista).toBeVisible();
    await foto("cliente-ultimo-campo");
    await pg.goto(`/fiscal/nfse/${nota.id}`);
    await pg.getByRole("button", { name: /Compartilhar/ }).click();
    await pg.getByTestId("enviar-email").click();
    await pg.getByTestId("email-para").fill("tomador@");
    await expect(lista).toBeVisible();
    await foto("janela-lista");
    await contexto.close();
  }
  expect("capturas", "reprova de propósito: baixar o relatório").toBe("baixar");
});
