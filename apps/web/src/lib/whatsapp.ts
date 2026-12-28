import { escolherDocumento, modoToque } from "./documentos.ts";
import { abrirNovaAba, digits } from "./format.ts";

/** Há número para abrir o WhatsApp? (decide se o botão aparece) */
export const temWhatsApp = (telefone?: string | null) => digits(telefone) !== "";

/**
 * Link do WhatsApp (wa.me). DDI 55 só quando o número tem até 11 dígitos; texto codificado.
 * Sem telefone, abre a escolha de contato. Sem texto (undefined), o link não leva `?text=`.
 * O envio automático depende de provedor.
 */
export function linkWhatsApp(telefone?: string | null, texto?: string) {
  let n = digits(telefone);
  if (n && n.length <= 11) n = "55" + n;
  return `https://wa.me/${n}${texto === undefined ? "" : `?text=${encodeURIComponent(texto)}`}`;
}

/** Abre o link: janela nova no computador; no toque, a folha «Imprimir e compartilhar». `seBloqueada`: veja `avisoPopupBloqueado` (DUP-169). */
export function abrirWhatsApp(url: string, seBloqueada?: () => void) {
  if (modoToque()) escolherDocumento({ whatsapp: url, texto: new URL(url).searchParams.get("text") ?? url });
  else abrirNovaAba(url, { seBloqueada });
}
