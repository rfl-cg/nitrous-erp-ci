import { useQuery } from "@tanstack/react-query";
import { brl } from "../../lib/format";
import { api } from "../../lib/session";
import { ErroCarregar, estadoDaLista } from "../../ui/ErroCarregar";
import { Spinner } from "../../ui/ui";
import { LinkMercadoPago } from "../financeiro/LinkMercadoPago";
import { dataBRd } from "./comum";

// MP-02b: «Gerar link de pagamento» no detalhe da venda. O link do Mercado Pago é da conta a receber (a parcela da venda): com uma
// parcela em aberto é a dela; com várias, cada parcela mostra o próprio bloco (gerar, copiar, consultar, cancelar). A regra, a
// idempotência e a conexão são as da MP-01 (LinkMercadoPago).
export function LinkPagamentoVenda({ pedidoId }: { pedidoId: string }) {
  const q = useQuery({ queryKey: ["mp-venda", pedidoId], queryFn: () => api.call(api.client.GET("/vendas/{id}/mercado-pago", { params: { path: { id: pedidoId } } })) });
  if (!q.data && estadoDaLista(q, false) === "erro") return <ErroCarregar q={q} oque="as parcelas da venda" />;
  if (q.isLoading) return <Spinner />;
  const ps = q.data?.parcelas ?? [];
  if (ps.length === 0)
    return (
      <p className="muted" data-testid="mp-venda-vazio">
        Esta venda não tem conta a receber. Troque a situação para uma que lance no financeiro e informe as parcelas para gerar o link.
      </p>
    );
  if (!ps.some((p) => p.aberta))
    return (
      <p className="muted" data-testid="mp-venda-quitada">
        Todas as parcelas desta venda já foram recebidas: não há saldo para cobrar.
      </p>
    );
  return (
    <div data-testid="mp-venda" style={{ display: "grid", gap: 14 }}>
      {ps.map((p) => (
        <section key={p.lancamento_id} data-testid="mp-venda-parcela">
          <div style={{ display: "flex", justifyContent: "space-between", gap: 8, marginBottom: 6 }}>
            <b>{p.parcelas > 1 ? `Parcela ${p.parcela}/${p.parcelas}` : "Parcela única"}</b>
            <span className="muted">
              vence {dataBRd(p.vencimento)} · {p.aberta ? `saldo ${brl(p.saldo)}` : "quitada"}
            </span>
          </div>
          {p.aberta && <LinkMercadoPago lancamentoId={p.lancamento_id} />}
        </section>
      ))}
    </div>
  );
}
