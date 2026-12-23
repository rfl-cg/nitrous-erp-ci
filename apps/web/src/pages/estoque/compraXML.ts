import type { Schemas } from "@nitrous/api-client";
import { consumirJson, gravarJson } from "../../lib/armazenamento";

// A prévia da compra lida do XML viaja da lista (ou das Notas de compra) para o formulário novo pelo armazenamento da sessão (aba).
const CHAVE = "compra-xml";

// COM-03: o último arquivo lido fica na memória da página para reconferir a nota com outro pedido (some ao recarregar).
let ultimoArquivoXML: File | undefined;
export const arquivoXMLLido = () => ultimoArquivoXML;

/** Devolve false se o navegador não deixou guardar a prévia: quem chama avisa em vez de abrir o formulário vazio. */
export function guardarPreviaCompraXML(compra: Schemas["CompraXML"], arquivo?: File): boolean {
  ultimoArquivoXML = arquivo;
  return gravarJson("sessao", CHAVE, compra);
}

export const MSG_SEM_PREVIA = "Não foi possível abrir a prévia neste navegador.";

/** Lê e apaga a prévia (uso único). Sem prévia, armazenamento bloqueado ou valor quebrado: undefined. */
export function consumirPreviaCompraXML(): Schemas["CompraXML"] | undefined {
  const ehCompra = (v: unknown): v is Schemas["CompraXML"] => typeof v === "object" && Array.isArray((v as Schemas["CompraXML"]).itens);
  return consumirJson<Schemas["CompraXML"] | undefined>("sessao", CHAVE, undefined, ehCompra);
}
