import { emailUnico } from "./helpers/empresa";
import { criarPedidoPublico } from "./helpers/pedido-publico";
import { test, expect } from "@playwright/test";
test("cliente assina o link uma vez", async ({ browser }, info) => {
 const page=await browser.newPage();
 try {
 const {api,pedido}=await criarPedidoPublico(page.request,"Aceite E2E",emailUnico("aceite", info),{assinatura:true});
 await page.goto(`/p/${pedido.token}`);
 await page.getByLabel("Nome completo").fill("Cliente do Aceite");
 await page.getByLabel("Li e concordo com este documento").check();
 await page.getByRole("button",{name:"Aceitar e assinar",exact:true}).click();
 await expect(page.getByRole("status")).toContainText("Assinado por Cliente do Aceite em");
 await expect(page.getByRole("button",{name:"Aceitar e assinar",exact:true})).toHaveCount(0);
 await page.reload();
 await expect(page.getByRole("status")).toContainText("Assinado por Cliente do Aceite em");
 const print=await api.get(`/orcamentos/${pedido.id}/impressao`);
 expect(print.assinatura.nome).toBe("Cliente do Aceite");
 } finally {await page.close();}
});
