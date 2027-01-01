import { expect, test } from "@playwright/test";
import { crc32 } from "node:zlib";
import { conferirAlturaDeToque, verificaLayout, semRolagemLateral } from "./helpers/layout";
import { CNPJ_LOJA, configFiscal, xmlNFSe } from "./helpers/nfse";
import { perfil } from "./helpers/perfil";
import { cadastrarEmpresa, emailUnico, SENHA } from "./helpers/empresa";
import { TEMPO } from "./helpers/tempos";
import { MEIO_DIA_FISCAL } from "./datas";
import { notaNoCelular } from "./helpers/nota-celular";

// Importar XML de NFS-e (padrão nacional): serviço tomado (Notas de compras) e nota emitida em outro sistema (Notas de serviços),
// avulso, em vários arquivos ou em .zip. Roda no desktop e nos 5 perfis de toque, sem rolagem lateral e com alvos de 44 px.

const PREST_EXTERNO = "22333444000181";

/** .zip sem compressão (método 0), o bastante para o teste. */
function zip(arquivos: { nome: string; dados: Buffer }[]) {
  const locais: Buffer[] = [];
  const centrais: Buffer[] = [];
  let deslocamento = 0;
  for (const a of arquivos) {
    const nome = Buffer.from(a.nome);
    const crc = crc32(a.dados);
    const local = Buffer.alloc(30);
    local.writeUInt32LE(0x04034b50, 0);
    local.writeUInt16LE(20, 4);
    local.writeUInt32LE(crc, 14);
    local.writeUInt32LE(a.dados.length, 18);
    local.writeUInt32LE(a.dados.length, 22);
    local.writeUInt16LE(nome.length, 26);
    const central = Buffer.alloc(46);
    central.writeUInt32LE(0x02014b50, 0);
    central.writeUInt16LE(20, 4);
    central.writeUInt16LE(20, 6);
    central.writeUInt32LE(crc, 16);
    central.writeUInt32LE(a.dados.length, 20);
    central.writeUInt32LE(a.dados.length, 24);
    central.writeUInt16LE(nome.length, 28);
    central.writeUInt32LE(deslocamento, 42);
    locais.push(local, nome, a.dados);
    centrais.push(central, nome);
    deslocamento += 30 + nome.length + a.dados.length;
  }
  const dirCentral = Buffer.concat(centrais);
  const fim = Buffer.alloc(22);
  fim.writeUInt32LE(0x06054b50, 0);
  fim.writeUInt16LE(arquivos.length, 8);
  fim.writeUInt16LE(arquivos.length, 10);
  fim.writeUInt32LE(dirCentral.length, 12);
  fim.writeUInt32LE(deslocamento, 16);
  return Buffer.concat([...locais, dirCentral, fim]);
}

test("importar XML de NFS-e: tomada em Notas de compras e emitida em Notas de serviços (xml, vários e zip)", async ({ page }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const { toque: touch, celular } = perfil(info);
  const minimo = 44;
  const email = emailUnico("importa.nfse", info);
  await cadastrarEmpresa(page, "Mercado Importa NFSe", email, { nome: "Admin Importa" });
  // A configuração fiscal da loja (o CNPJ decide o sentido de cada nota) vai pela API com o token do próprio usuário.
  const login = await page.request.post("/v1/auth/login", { data: { email, senha: SENHA } });
  expect(login.ok()).toBeTruthy();
  const headers = { Authorization: `Bearer ${(await login.json()).access_token}` };
  const cfg = await page.request.put("/v1/fiscal/config", { headers, data: configFiscal("Mercado Importa NFSe Ltda", "Mercado Importa NFSe") });
  expect(cfg.ok(), await cfg.text()).toBeTruthy();

  const tomada = xmlNFSe(PREST_EXTERNO, "Beta Consultoria Ltda", CNPJ_LOJA, "Mercado Importa NFSe Ltda", 9001, 11, "300.00");
  const tomada2 = xmlNFSe(PREST_EXTERNO, "Beta Consultoria Ltda", CNPJ_LOJA, "Mercado Importa NFSe Ltda", 9002, 12, "120.00");
  const emitida = xmlNFSe(CNPJ_LOJA, "Mercado Importa NFSe Ltda", "11444777000161", "Comercial Serra Ltda", 9003, 31, "1000.00");
  const emitida2 = xmlNFSe(CNPJ_LOJA, "Mercado Importa NFSe Ltda", "11444777000161", "Comercial Serra Ltda", 9004, 32, "450.00");
  const arq = (nome: string, xml: string) => ({ name: nome, mimeType: "text/xml", buffer: Buffer.from(xml) });

  // ---- Notas de compras: NFS-e de serviços (tomada) ----
  await page.clock.setFixedTime(MEIO_DIA_FISCAL); // as listas abrem no mês dos XMLs
  await page.goto("/fiscal/notas-compras");
  await page.getByTestId("importar-compras").click();
  await page.getByTestId("importar-nfse-compras").click();
  await expect(page.getByRole("dialog", { name: "Importar NFS-e de serviços" })).toBeVisible();
  if (touch) {
    const area = await page.getByTestId("area-importar-nfse").boundingBox();
    conferirAlturaDeToque(area!.height, "área de soltar com 44 px");
    await verificaLayout(page, { minimo });
  }
  await page.getByTestId("arquivos-nfse").setInputFiles([arq("tomada.xml", tomada), arq("lixo.xml", "nada"), arq("emitida-aqui.xml", emitida)]);
  const resultado = page.getByTestId("resultado-importacao");
  await expect(resultado).toContainText("3 arquivos: 1 importado, 0 já existiam na lista, 2 com erro");
  await expect(resultado).toContainText("XML recusado");
  await expect(resultado).toContainText("tomador desta NFS-e não é uma loja da empresa");
  await expect(resultado).toContainText("Sem assinatura");
  await semRolagemLateral(page, { referencia: "janela", tolerancia: 1 });
  if (touch) await verificaLayout(page, { minimo });
  // o mesmo XML de novo é duplicado (idempotente) e o .zip entra com o outro
  await page.getByTestId("arquivos-nfse").setInputFiles([arq("tomada.xml", tomada)]);
  await expect(resultado).toContainText("1 já existia na lista");
  await page.getByTestId("arquivos-nfse").setInputFiles([{ name: "lote.zip", mimeType: "application/zip", buffer: zip([{ nome: "pasta/tomada2.xml", dados: Buffer.from(tomada2) }, { nome: "pasta/leia-me.txt", dados: Buffer.from("oi") }]) }]);
  await expect(resultado).toContainText("1 importado,");
  await expect(resultado).toContainText("lote.zip/pasta/tomada2.xml");
  await page.getByTestId("fechar-importar-nfse").click();
  const linhas = page.getByTestId("linha-nota-compra");
  await expect(linhas).toHaveCount(2);
  await expect(linhas.filter({ hasText: "9001" })).toContainText("NFS-e");
  await expect(linhas.filter({ hasText: "9001" })).toContainText("Beta Consultoria Ltda");
  // NFS-e não gera compra de produtos nem manifestação
  // no celular as ações ficam na folha de cada nota: abre uma a uma antes de conferir
  if (notaNoCelular(page))
    for (const linha of await linhas.all()) {
      await linha.click();
      await expect(page.getByRole("dialog")).toBeVisible();
      await expect(page.getByTestId("gerar-compra")).toHaveCount(0);
      await expect(page.getByTestId("manifestar")).toHaveCount(0);
      await page.keyboard.press("Escape");
      await expect(page.getByRole("dialog")).toHaveCount(0);
    }
  await expect(page.getByTestId("gerar-compra")).toHaveCount(0);
  await expect(page.getByTestId("manifestar")).toHaveCount(0);
  await semRolagemLateral(page, { referencia: "janela", tolerancia: 1 });
  if (touch) await verificaLayout(page, { minimo });

  // ---- Notas de serviços: Importar XMLs (emitida em outro sistema) ----
  await page.goto("/fiscal/nfse");
  await page.getByRole("button", { name: /Mais ações/ }).click();
  if (celular) {
    // CEL-15B: no celular «Mais ações» abre FolhaDeAcoes e a lista usa linhas (`<li>`), não `<table>`
    await page.getByRole("button", { name: "Importar XMLs" }).click();
  } else {
    await page.getByTestId("importar-xmls-nfse").click();
  }
  await expect(page.getByRole("dialog", { name: "Importar XMLs de NFS-e" })).toBeVisible();
  await page.getByTestId("arquivos-nfse").setInputFiles([arq("emitida.xml", emitida), arq("emitida2.xml", emitida2), arq("tomada.xml", tomada)]);
  await expect(resultado).toContainText("3 arquivos: 2 importados, 0 já existiam na lista, 1 com erro");
  await expect(resultado).toContainText("prestador desta NFS-e (CNPJ");
  await semRolagemLateral(page, { referencia: "janela", tolerancia: 1 });
  await page.getByTestId("fechar-importar-nfse").click();
  // UI-05: a regra que escondia a 5ª coluna de toda tabela no celular agora só vale em `.col5-oculta-cel`; o cliente aparece também no toque
  await expect(page.getByText("Comercial Serra Ltda").first()).toBeVisible();
  await expect(page.getByText("importada", { exact: true }).first()).toBeVisible();
  // o filtro de situação também tem a opção «Aprovada» (escondida): conta a situação na linha da tabela
  if (celular) {
    await expect(page.getByTestId("linha-nfse").filter({ hasText: "Aprovada" }).first()).toBeVisible();
  } else {
    await expect(page.getByRole("row", { name: /Aprovada/ }).first()).toBeVisible();
  }
  await semRolagemLateral(page, { referencia: "janela", tolerancia: 1 });
  if (touch) await verificaLayout(page, { minimo });
});
