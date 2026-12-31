// Hash do documento de campo (VC-07): puro e sem rede, para o app e o E2E calcularem o mesmo valor.
import { sha256Hex } from "../../lib/sha256";
import type { RascunhoCampo } from "./carrinho";

export type DocumentoCampo = Pick<RascunhoCampo, "linhas" | "cliente" | "pagamento" | "desconto" | "desconto_tipo" | "observacoes" | "frete" | "cupom" | "cupom_calculo">;

/** Cópia com as chaves em ordem, para o mesmo conteúdo dar sempre o mesmo texto. */
const estavel = (v: unknown): unknown => (Array.isArray(v) ? v.map(estavel) : v && typeof v === "object" ? Object.fromEntries(Object.entries(v as Record<string, unknown>).filter(([, x]) => x !== undefined).sort(([a], [b]) => (a < b ? -1 : 1)).map(([k, x]) => [k, estavel(x)])) : v);

/**
 * SHA-256 do que o cliente está aceitando: cliente, itens (produto, quantidade, preço, desconto), desconto geral, pagamento e
 * observações. Mudou qualquer um, o hash muda e a assinatura deixa de valer («documento alterado»). O dia-base do pagamento
 * fica de fora: ele só marca quando o vendedor confirmou, não o que foi combinado.
 */
export function hashDocumento(d: DocumentoCampo): string {
  const { base: _base, ...pagamento } = d.pagamento ?? ({} as NonNullable<DocumentoCampo["pagamento"]>);
  void _base;
  return sha256Hex(
    JSON.stringify(
      estavel({
        v: 1,
        cliente: d.cliente?.id ?? "",
        linhas: d.linhas.map((l) => ({ i: l.item_id, q: l.quantidade, t: l.tabela_id, u: l.valor_unit, d: l.desconto, dt: l.desconto_tipo, p: l.promo?.desconto })),
        desconto: d.desconto ?? "",
        desconto_tipo: d.desconto_tipo ?? "",
        pagamento: d.pagamento ? pagamento : null,
        obs: (d.observacoes ?? "").trim(),
        // só quando há: a assinatura colhida antes destes campos continua valendo
        ...(d.frete ? { frete: d.frete } : {}),
        ...(d.cupom ? { cupom: d.cupom, cupom_desconto: d.cupom_calculo?.desconto } : {}),
      }),
    ),
  );
}

