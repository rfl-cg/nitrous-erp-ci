import { msgErroSimples } from "../lib/erro";
import "./aprovacao.css";
import type { Schemas } from "@nitrous/api-client";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useEffect, useRef, useState } from "react";
import { brl, contagem, dataHoraBR } from "../lib/format";
import { api, useCan } from "../lib/session";
import { SO_AVISA, type OpcoesAviso } from "../lib/query-client";
import { ErroCarregar, estadoDaLista } from "./ErroCarregar";
import { VALOR_OCULTO } from "./Protegido";
import { Input, useToast } from "./ui";
import { useAcaoUnica } from "./useAcaoUnica";
import { brlCusto, virgula } from "../lib/numeros";

// OE-19 e ALC-02: alçada de compra, de pagamento e de venda. Pequena caixa na gaveta da compra, na tela da conta a pagar e na da venda: mostra se o valor
// precisa de aprovação, pede a aprovação e deixa quem pode aprovar ou rejeitar (a caixa cheia de pedidos é a P-01b).
// Sem regra ligada (o padrão), ou com o valor abaixo do limite, não aparece nada.

export const AVISO_ACIMA_DO_MAXIMO = "O documento excede o valor máximo que você pode aprovar: a decisão é de outra pessoa.";

// Os botões de decidir um pedido de alçada: na caixa do documento e na fila, para os pedidos sem tela própria (exportação, devolução de crédito, pagamento de compra).
export function DecidirAprovacao({ id, aoDecidir }: { id: string; aoDecidir?: () => void }) {
  const [rejeitando, setRejeitando] = useState(false);
  const [motivo, setMotivo] = useState("");
  const { aprovar, rejeitar, enviando } = useDecidirAprovacao(id, aoDecidir);
  if (!rejeitando)
    return (
      <div className="aprov-acoes">
        <button className="btn primary" onClick={aprovar} disabled={enviando} data-testid="aprovar">
          Aprovar
        </button>
        <button className="btn" onClick={() => setRejeitando(true)} disabled={enviando} data-testid="rejeitar">
          Rejeitar
        </button>
      </div>
    );
  return (
    <div className="aprov-acoes">
      <Input value={motivo} maxLength={300} placeholder="Motivo da rejeição" aria-label="Motivo da rejeição" onChange={(e) => setMotivo(e.target.value)} data-testid="motivo-rejeicao" />
      <button className="btn primary" onClick={() => rejeitar(motivo)} disabled={enviando || !motivo.trim()} data-testid="confirmar-rejeicao">
        Confirmar rejeição
      </button>
      <button className="btn ghost" onClick={() => setRejeitando(false)} disabled={enviando}>
        Voltar
      </button>
    </div>
  );
}

/** Aprovar ou rejeitar um pedido de alçada: a mesma chamada na caixa do documento e na tela do celular (CEL-06). */
export function useDecidirAprovacao(id: string, aoDecidir?: () => void) {
  const qc = useQueryClient();
  const toast = useToast();
  // a trava é uma só para as duas decisões: o toque repetido não aprova nem rejeita de novo
  const { executar: decidir, ocupado: enviando } = useAcaoUnica(async (fn: () => Promise<unknown>, ok: string) => {
    try {
      await fn();
      await Promise.all(["aprovacao", "mcp-aprovacoes", "notificacoes"].map((k) => qc.invalidateQueries({ queryKey: [k] })));
      aoDecidir?.();
      toast(ok);
    } catch (e) {
      toast(msgErroSimples(e), "erro");
    }
  });
  const aprovar = () => decidir(() => api.call(api.client.POST("/aprovacoes/{id}/aprovar", { params: { path: { id } }, body: {} })), "Aprovado");
  const rejeitar = (motivo: string) => decidir(() => api.call(api.client.POST("/aprovacoes/{id}/rejeitar", { params: { path: { id } }, body: { motivo } })), "Rejeitado");
  return { aprovar, rejeitar, enviando };
}

type Lado = Schemas["AprovacaoMudancaLado"];

// edicao-58: o que a alteração muda, linha a linha. Os valores de compra não vêm para quem não vê custo: fica só «custo alterado».
export function Mudancas({ m }: { m: Schemas["AprovacaoMudancas"] }) {
  const descontoVenda = (l: Lado) => (l.desconto_tipo === "percentual" ? `${virgula(l.desconto ?? "0")}%` : brl(l.desconto));
  const inteira = (l: Lado) =>
    `${virgula(l.quantidade)} ${l.unidade}${l.preco_unit ? ` a ${brl(l.preco_unit)}` : ""}${l.custo_unit ? ` a ${brlCusto(l.custo_unit)}` : ""}`;
  const parte = (c: string, a: Lado, d: Lado) => {
    if (c === "quantidade") return `quantidade ${virgula(a.quantidade)} → ${virgula(d.quantidade)}`;
    if (c === "embalagem") return `embalagem ${a.unidade} → ${d.unidade}`;
    if (c === "preço") return `preço ${brl(a.preco_unit)} → ${brl(d.preco_unit)}`;
    if (c === "custo") return d.custo_unit ? `custo ${brlCusto(a.custo_unit)} → ${brlCusto(d.custo_unit)}` : "custo alterado";
    if (d.preco_unit) return `desconto ${descontoVenda(a)} → ${descontoVenda(d)}`;
    return d.custo_desconto ? `desconto ${brl(a.custo_desconto)} → ${brl(d.custo_desconto)}` : "desconto alterado";
  };
  const total = m.total_depois ? [m.total_antes, m.total_depois] : [m.custo_total_antes, m.custo_total_depois];
  const quantas = (m.pessoa ? 1 : 0) + (m.linhas?.length ?? 0);
  return (
    <>
    <small className="aprov-mudancas-total" data-testid="aprovacao-mudancas-total">{contagem(quantas, "alteração", "alterações")}</small>
    <ul className="aprov-mudancas" data-testid="aprovacao-mudancas" aria-label="Alterações">
      {m.pessoa && (
        <li>
          <b>{m.pessoa.papel === "cliente" ? "Cliente" : "Fornecedor"}</b>: {m.pessoa.de} → {m.pessoa.para}
        </li>
      )}
      {(m.linhas ?? []).map((l, i) => (
        <li key={i}>
          <b>{l.item}</b>:{" "}
          {l.tipo === "incluida" && l.depois && `incluído, ${inteira(l.depois)}`}
          {l.tipo === "removida" && l.antes && `removido, era ${inteira(l.antes)}`}
          {l.tipo === "alterada" && (l.mudou ?? []).map((c) => parte(c, l.antes!, l.depois!)).join("; ")}
        </li>
      ))}
      {total[1] && total[0] !== total[1] && (
        <li>
          <b>Total</b>: {brl(total[0])} → {brl(total[1])}
        </li>
      )}
    </ul>
    </>
  );
}

// soTeto: a caixa só aparece por causa de um teto (o pagamento no ato, na tela da compra); a alçada de sempre continua na caixa dela.
type TipoDeAlcada = "compra" | "pagamento" | "venda";

/** A alçada do documento: se precisa de aprovação e o pedido em aberto. `ver` é `false` para quem não enxerga a alçada. */
export function useSituacaoDaAlcada(tipo: TipoDeAlcada, alvoId: string, opcoes?: OpcoesAviso) {
  const can = useCan();
  const ver = can("alcada.ver|alcada.aprovar|alcada.solicitar");
  // erro-silencioso: devolvida ao chamador; AprovacaoCaixa (computador e PaginaDoCelular.tsx) exibe ErroCarregar
  const q = useQuery({
    queryKey: ["aprovacao", tipo, alvoId],
    enabled: ver,
    retry: false,
    ...opcoes,
    queryFn: () => api.call(api.client.GET("/aprovacoes/situacao", { params: { query: { tipo, alvo_id: alvoId } } })),
  });
  return { q, ver };
}

/** `soAvisa`: a página já lê esta alçada; a caixa, que monta depois, não refaz a leitura que falhou (senão o erro some sozinho).
 *  `semDecidir`: quem aprova decide em outro lugar da tela (o celular tem o botão no pé e uma tela própria). */
export function AprovacaoCaixa({ tipo, alvoId, aoMudar, lancada, soTeto, semDecidir, soAvisa }: { tipo: TipoDeAlcada; alvoId: string; aoMudar?: () => void; lancada?: boolean; soTeto?: boolean; semDecidir?: boolean; soAvisa?: boolean }) {
  const can = useCan();
  const qc = useQueryClient();
  const toast = useToast();
  const [enviando, setEnviando] = useState(false);
  const { q, ver } = useSituacaoDaAlcada(tipo, alvoId, soAvisa ? SO_AVISA : undefined);
  const s = q.data;
  // UX-32: sem resposta a caixa não pode sumir (a pessoa acharia que não precisa de aprovação); só avisa, nenhum botão da tela trava e o servidor segue decidindo
  if (ver && estadoDaLista(q, false) === "erro") return soTeto ? null : <ErroCarregar q={q} compacto titulo="Não foi possível conferir a alçada" />;
  // edicao-58: o pedido da alteração de uma compra paga no ato é de pagamento: aparece na compra mesmo sem teto
  if (!s || (!s.exigida && !s.aprovacao) || (soTeto && !s.teto && !s.alteracao)) return null;
  const ap = s.aprovacao;
  const objeto = tipo === "compra" ? "A compra" : tipo === "venda" ? "A venda" : "O pagamento";
  const acao = tipo === "compra" ? "lançar estoque e financeiro" : tipo === "venda" ? "concretizar" : "baixar";
  // custo-58: com o custo oculto o valor da compra vem vazio e a frase segue sem ele
  const quanto = s.valor ? `é de ${brl(s.valor)}` : "";
  const regra = tipo === "venda" ? [s.limite && `valor de ${brl(s.limite)}`, s.limite_desconto && `desconto médio de ${virgula(s.limite_desconto)}%`].filter(Boolean).join(" ou ") : "";

  const rodar = async (fn: () => Promise<unknown>, ok: string) => {
    setEnviando(true);
    try {
      await fn();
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
  const podePedir = can("alcada.solicitar|estoque.compras.editar|financeiro.baixar|vendas.vendas.editar|vendas.vendas.criar|vendas.orcamentos.editar");

  let estado: "pendente" | "liberada" | "rejeitada" | "precisa" | "negado" | "alteracao";
  if (s.teto_negado) estado = "negado"; // acima do máximo nada libera: nem pedido, nem decisão que sirva
  else if (s.alteracao && ap?.estado === "aprovada") estado = "alteracao";
  else if (s.liberada) estado = "liberada";
  else if (ap?.estado === "pendente") estado = "pendente";
  else if (ap?.estado === "rejeitada" && s.exigida) estado = "rejeitada";
  else if (s.exigida) estado = "precisa";
  else return null;

  return (
    <section className={`aprov-caixa aprov-${estado}`} aria-label={soTeto ? "Aprovação do pagamento" : "Aprovação"} data-testid={soTeto ? "aprovacao-caixa-pagamento" : "aprovacao-caixa"} data-estado={estado}>
      <div className="aprov-linha">
        {estado === "pendente" && <span className="status s-wait" data-testid="aprovacao-badge">Aguardando aprovação</span>}
        {estado === "liberada" && <span className="status s-ok" data-testid="aprovacao-badge">Aprovada</span>}
        {estado === "rejeitada" && <span className="status s-cancel" data-testid="aprovacao-badge">Aprovação rejeitada</span>}
        {estado === "precisa" && <span className="status s-draft" data-testid="aprovacao-badge">Precisa de aprovação</span>}
        {estado === "negado" && <span className="status s-cancel" data-testid="aprovacao-badge">Acima do teto</span>}
        {estado === "alteracao" && <span className="status s-ok" data-testid="aprovacao-badge">Alteração aprovada</span>}
        <small>
          {estado === "pendente" && ap && `Pedida por ${ap.solicitante} em ${dataHoraBR(ap.solicitada_em)}${ap.valor ? ` (${brl(ap.valor)})` : ""}.${ap.teto ? ` Aprovar libera: ${ap.teto}.` : ""}`}
          {estado === "negado" && s.teto_negado}
          {estado === "alteracao" && ap && `Por ${ap.decisor || "—"}${ap.decidida_em ? ` em ${dataHoraBR(ap.decidida_em)}` : ""}. Abra a edição, faça a mesma alteração e salve.`}
          {estado === "liberada" && ap && `Por ${ap.decisor || "—"}${ap.decidida_em ? ` em ${dataHoraBR(ap.decidida_em)}` : ""}${ap.decisao_motivo ? `: ${ap.decisao_motivo}` : ""}.`}
          {estado === "rejeitada" && ap && `Por ${ap.decisor || "—"}: ${ap.decisao_motivo}.`}
          {(estado === "pendente" || estado === "precisa") && (ap?.valor_oculto || s.valor_oculto) && <span data-testid="valor-oculto"> {VALOR_OCULTO}. </span>}
          {estado === "precisa" &&
            (s.mudou
              ? s.mudou
              : s.teto
              ? `${objeto} ${quanto ? `${quanto} e ` : ""}excede o ${s.teto_de ? "" : "seu "}${tipo === "compra" ? "teto mensal de compras" : "teto de pagamentos no dia"}${s.teto_de ? ` ${s.teto_de}` : ""}: solicite a aprovação ou a liberação do gerente.`
              : tipo === "venda"
              ? `${objeto} é de ${brl(s.valor)} com desconto médio de ${virgula(s.desconto)}%, acima da alçada (${regra}): ${lancada ? "para aumentar o total ou o desconto, ou reativar a venda, é preciso aprovação." : `só é possível ${acao} após a aprovação.`}`
              : quanto
              ? `${objeto} ${quanto}, acima da alçada de ${brl(s.limite)}: só é possível ${acao} após a aprovação.`
              : `${objeto} está acima da alçada: só é possível ${acao} após a aprovação.`)}
        </small>
      </div>
      {(estado === "pendente" || estado === "alteracao") && s.alteracao && ap?.mudancas && (
        <div data-testid="aprovacao-alteracao-resumo">
          <small>Alterações</small>
          <Mudancas m={ap.mudancas} />
        </div>
      )}
      {estado === "pendente" && ap?.teto_resumo && <small data-testid="aprovacao-teto-resumo">{ap.teto_resumo}</small>}
      {estado === "pendente" && ap?.pode_decidir && !semDecidir && <DecidirAprovacao id={ap.id} aoDecidir={aoMudar} />}
      {estado === "pendente" && ap && !ap.pode_decidir && can("alcada.aprovar") && <small className="muted">{ap.acima_do_maximo ? AVISO_ACIMA_DO_MAXIMO : "Quem pediu não pode aprovar o próprio pedido: outra pessoa com a permissão decide."}</small>}
      {(estado === "precisa" || estado === "rejeitada") && podePedir && (
        <div className="aprov-acoes">
          <button className="btn primary" onClick={pedir} disabled={enviando} data-testid="solicitar-aprovacao">
            {estado === "rejeitada" ? "Pedir novamente" : "Solicitar aprovação"}
          </button>
        </div>
      )}
    </section>
  );
}

// edicao-58: a gravação recusada numa compra lançada ou venda concretizada (fornecedor, cliente ou itens) tem saída sem desfazer o
// lançamento: pedir a aprovação da alteração e, depois de aprovada, salvar de novo.
export function PedirAlteracao({ tipo, alvoId, recusa }: { tipo: "compra" | "venda"; alvoId: string; recusa: string }) {
  const can = useCan();
  const qc = useQueryClient();
  const toast = useToast();
  const caixa = useRef<HTMLElement>(null);
  const [enviando, setEnviando] = useState(false);
  const [pedido, setPedido] = useState(false);
  const [falha, setFalha] = useState("");
  useEffect(() => {
    caixa.current?.scrollIntoView({ block: "center" }); // entre chaves: o navegador novo devolve uma promessa, e o React a chamaria na saída
  }, []);
  const pedir = async () => {
    setEnviando(true);
    try {
      await api.call(api.client.POST("/aprovacoes", { body: { tipo, alvo_id: alvoId, alteracao: true } }));
      await qc.invalidateQueries({ queryKey: ["aprovacao"] });
      setPedido(true);
      toast("Aprovação solicitada");
    } catch (e) {
      setFalha(msgErroSimples(e));
      toast(msgErroSimples(e), "erro");
    } finally {
      setEnviando(false);
    }
  };
  return (
    <section ref={caixa} className="aprov-caixa" aria-label="Aprovação da alteração" data-testid="aprovacao-alteracao">
      <div className="aprov-linha">
        <span className={`status ${pedido ? "s-wait" : "s-draft"}`}>{pedido ? "Aguardando aprovação" : "Precisa de aprovação"}</span>
        <small>{pedido ? "Pedido enviado. Depois de aprovado, salve novamente esta mesma alteração." : falha || recusa}</small>
      </div>
      {!pedido && can("alcada.solicitar|estoque.compras.editar|vendas.vendas.editar") && (
        <div className="aprov-acoes">
          <button type="button" className="btn primary" onClick={pedir} disabled={enviando} data-testid="solicitar-alteracao">
            Pedir aprovação da alteração
          </button>
        </div>
      )}
    </section>
  );
}
