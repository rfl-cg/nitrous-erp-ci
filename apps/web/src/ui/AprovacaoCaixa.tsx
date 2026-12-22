import { msgErroSimples } from "../lib/erro";
import "./aprovacao.css";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { brl, dataHoraBR } from "../lib/format";
import { api, useCan } from "../lib/session";
import { ErroCarregar, estadoDaLista } from "./ErroCarregar";
import { Input, useToast } from "./ui";
import { virgula } from "../lib/numeros";

// OE-19 e ALC-02: alçada de compra, de pagamento e de venda. Pequena caixa na gaveta da compra, na tela da conta a pagar e na da venda: mostra se o valor
// precisa de aprovação, pede a aprovação e deixa quem pode aprovar ou rejeitar (a caixa cheia de pedidos é a P-01b).
// Sem regra ligada (o padrão), ou com o valor abaixo do limite, não aparece nada.

export function AprovacaoCaixa({ tipo, alvoId, aoMudar, lancada }: { tipo: "compra" | "pagamento" | "venda"; alvoId: string; aoMudar?: () => void; lancada?: boolean }) {
  const can = useCan();
  const qc = useQueryClient();
  const toast = useToast();
  const [rejeitando, setRejeitando] = useState(false);
  const [motivo, setMotivo] = useState("");
  const [enviando, setEnviando] = useState(false);
  const ver = can("alcada.ver|alcada.aprovar|alcada.solicitar");
  const q = useQuery({
    queryKey: ["aprovacao", tipo, alvoId],
    enabled: ver,
    retry: false,
    queryFn: () => api.call(api.client.GET("/aprovacoes/situacao", { params: { query: { tipo, alvo_id: alvoId } } })),
  });
  const s = q.data;
  // UX-32: sem resposta a caixa não pode sumir (a pessoa acharia que não precisa de aprovação); só avisa, nenhum botão da tela trava e o servidor segue decidindo
  if (ver && estadoDaLista(q, false) === "erro") return <ErroCarregar q={q} compacto titulo="Não foi possível conferir a alçada" />;
  if (!s || (!s.exigida && !s.aprovacao)) return null;
  const ap = s.aprovacao;
  const objeto = tipo === "compra" ? "A compra" : tipo === "venda" ? "A venda" : "O pagamento";
  const acao = tipo === "compra" ? "lançar estoque e financeiro" : tipo === "venda" ? "concretizar" : "baixar";
  const regra = tipo === "venda" ? [s.limite && `valor de ${brl(s.limite)}`, s.limite_desconto && `desconto médio de ${virgula(s.limite_desconto)}%`].filter(Boolean).join(" ou ") : "";

  const rodar = async (fn: () => Promise<unknown>, ok: string) => {
    setEnviando(true);
    try {
      await fn();
      setRejeitando(false);
      setMotivo("");
      await qc.invalidateQueries({ queryKey: ["aprovacao"] });
      aoMudar?.();
      toast(ok);
    } catch (e) {
      toast(msgErroSimples(e), "erro");
    } finally {
      setEnviando(false);
    }
  };
  const pedir = () => rodar(() => api.call(api.client.POST("/aprovacoes", { body: { tipo, alvo_id: alvoId } })), "Aprovação solicitada");
  const aprovar = (id: string) => rodar(() => api.call(api.client.POST("/aprovacoes/{id}/aprovar", { params: { path: { id } }, body: {} })), "Aprovado");
  const rejeitar = (id: string) => rodar(() => api.call(api.client.POST("/aprovacoes/{id}/rejeitar", { params: { path: { id } }, body: { motivo } })), "Rejeitado");
  const podePedir = can("alcada.solicitar|estoque.compras.editar|financeiro.baixar|vendas.vendas.editar|vendas.vendas.criar|vendas.orcamentos.editar");

  let estado: "pendente" | "liberada" | "rejeitada" | "precisa";
  if (s.liberada) estado = "liberada";
  else if (ap?.estado === "pendente") estado = "pendente";
  else if (ap?.estado === "rejeitada" && s.exigida) estado = "rejeitada";
  else if (s.exigida) estado = "precisa";
  else return null;

  return (
    <section className={`aprov-caixa aprov-${estado}`} aria-label="Aprovação" data-testid="aprovacao-caixa" data-estado={estado}>
      <div className="aprov-linha">
        {estado === "pendente" && <span className="status s-wait" data-testid="aprovacao-badge">Aguardando aprovação</span>}
        {estado === "liberada" && <span className="status s-ok" data-testid="aprovacao-badge">Aprovada</span>}
        {estado === "rejeitada" && <span className="status s-cancel" data-testid="aprovacao-badge">Aprovação rejeitada</span>}
        {estado === "precisa" && <span className="status s-draft" data-testid="aprovacao-badge">Precisa de aprovação</span>}
        <small>
          {estado === "pendente" && ap && `Pedida por ${ap.solicitante} em ${dataHoraBR(ap.solicitada_em)} (${brl(ap.valor)}).`}
          {estado === "liberada" && ap && `Por ${ap.decisor || "—"}${ap.decidida_em ? ` em ${dataHoraBR(ap.decidida_em)}` : ""}${ap.decisao_motivo ? `: ${ap.decisao_motivo}` : ""}.`}
          {estado === "rejeitada" && ap && `Por ${ap.decisor || "—"}: ${ap.decisao_motivo}.`}
          {estado === "precisa" &&
            (tipo === "venda"
              ? `${objeto} é de ${brl(s.valor)} com desconto médio de ${virgula(s.desconto)}%, acima da alçada (${regra}): ${lancada ? "para aumentar o total ou o desconto, ou reativar a venda, é preciso aprovação." : `só dá para ${acao} depois de aprovada.`}`
              : `${objeto} é de ${brl(s.valor)}, acima da alçada de ${brl(s.limite)}: só dá para ${acao} depois de aprovada.`)}
        </small>
      </div>
      {estado === "pendente" && ap?.pode_decidir && !rejeitando && (
        <div className="aprov-acoes">
          <button className="btn primary" onClick={() => aprovar(ap.id)} disabled={enviando} data-testid="aprovar">
            Aprovar
          </button>
          <button className="btn" onClick={() => setRejeitando(true)} disabled={enviando} data-testid="rejeitar">
            Rejeitar
          </button>
        </div>
      )}
      {estado === "pendente" && ap?.pode_decidir && rejeitando && (
        <div className="aprov-acoes">
          <Input value={motivo} maxLength={300} placeholder="Motivo da rejeição" aria-label="Motivo da rejeição" onChange={(e) => setMotivo(e.target.value)} data-testid="motivo-rejeicao" />
          <button className="btn primary" onClick={() => ap && rejeitar(ap.id)} disabled={enviando || !motivo.trim()} data-testid="confirmar-rejeicao">
            Confirmar rejeição
          </button>
          <button className="btn ghost" onClick={() => setRejeitando(false)} disabled={enviando}>
            Voltar
          </button>
        </div>
      )}
      {estado === "pendente" && ap && !ap.pode_decidir && can("alcada.aprovar") && <small className="muted">Quem pediu não pode aprovar o próprio pedido: outra pessoa com a permissão decide.</small>}
      {(estado === "precisa" || estado === "rejeitada") && podePedir && (
        <div className="aprov-acoes">
          <button className="btn primary" onClick={pedir} disabled={enviando} data-testid="solicitar-aprovacao">
            {estado === "rejeitada" ? "Pedir de novo" : "Solicitar aprovação"}
          </button>
        </div>
      )}
    </section>
  );
}
