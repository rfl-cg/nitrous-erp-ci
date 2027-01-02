import { type Schemas } from "@nitrous/api-client";
import { CheckCircle, DownloadSimple } from "@phosphor-icons/react";
import { useEffect, useState } from "react";
import { brl } from "../../lib/format";
import { msgErroSimples, statusDe } from "../../lib/erro";
import { chamarPublico, clientePublico } from "../../lib/publico";
import { Spinner } from "../../ui/ui";
import { dataBRd } from "./comum";
import { qtd } from "../../lib/numeros";

/** Página que o fornecedor abre pelo link do pedido de compra, sem login: vê o pedido, baixa o PDF e confirma (COM-01). */
export function PedidoCompraPublico({ token }: { token: string }) {
  const [p, setP] = useState<Schemas["PedidoCompraPublico"] | null>(null);
  const [erro, setErro] = useState("");
  const [previsao, setPrevisao] = useState("");
  const [obs, setObs] = useState("");
  const [aviso, setAviso] = useState("");
  const [enviando, setEnviando] = useState(false);
  const [feito, setFeito] = useState(false);
  useEffect(() => {
    let ativo = true;
    chamarPublico(clientePublico.GET("/publico/pedidos-compra/{token}", { params: { path: { token } } }))
      .then((d) => {
        if (!ativo) return;
        setP(d);
        setPrevisao(d.previsao_entrega);
        setObs(d.confirmacao_obs);
      })
      .catch((e: unknown) => {
        if (!ativo) return;
        // 4xx (menos o 429 do limite de tentativas): o link em si não serve; o resto (500, rede) é passageiro.
        const s = statusDe(e);
        const semLink = s !== undefined && s >= 400 && s < 500 && s !== 429;
        setErro(semLink ? "Este link não existe, expirou ou foi substituído por um mais recente. Solicite o pedido novamente ao comprador." : "Não foi possível abrir o pedido. Tente novamente.");
      });
    return () => {
      ativo = false;
    };
  }, [token]);
  if (erro)
    return (
      <div className="pub">
        <div className="empty-card">
          <h3>{erro}</h3>
        </div>
      </div>
    );
  if (!p) return <Spinner />;
  const confirmar = async () => {
    setEnviando(true);
    setAviso("");
    try {
      const r = await chamarPublico(clientePublico.POST("/publico/pedidos-compra/{token}/confirmar", { params: { path: { token } }, body: { previsao_entrega: previsao || undefined, observacoes: obs.trim() || undefined } }));
      setP(r);
      setFeito(true);
    } catch (e) {
      setAviso(msgErroSimples(e, "Não foi possível confirmar o pedido."));
    } finally {
      setEnviando(false);
    }
  };
  return (
    <div className="pub" data-testid="pedido-publico">
      <div className="pub-head">
        <div className="mark">{p.empresa.slice(0, 1).toUpperCase()}</div>
        <div>
          <b>{p.empresa}</b>
          <div className="muted" style={{ fontSize: 12.5 }}>
            Pedido de compra nº {p.numero} · {dataBRd(p.data)}
          </div>
        </div>
      </div>
      <h1 style={{ fontSize: 22, margin: "0 0 6px" }}>Olá, {p.fornecedor}!</h1>
      <p className="muted" style={{ marginTop: 0 }}>
        Entregar em {p.loja_entrega}
        {p.endereco_entrega && ` · ${p.endereco_entrega}`}
        {p.prazo_entrega && ` · até ${dataBRd(p.prazo_entrega)}`}
      </p>
      {p.mensagem && <div className="note">{p.mensagem}</div>}
      {feito && (
        <div className="note" style={{ background: "var(--success-bg)", color: "var(--success)" }} data-testid="pedido-confirmado-ok">
          <CheckCircle className="ic" /> Pedido confirmado. Agradecemos. É possível corrigir a previsão e confirmar novamente.
        </div>
      )}
      <div className="table-wrap">
        <table className="itab linhas-cartoes" aria-label="Itens do pedido">
          <thead>
            <tr>
              <th>Item</th>
              <th className="r">Quantidade</th>
              <th className="r">Valor unitário</th>
              <th className="r">Total</th>
            </tr>
          </thead>
          <tbody>
            {p.itens.map((i, n) => (
              <tr key={n}>
                <td className="nome" data-label="Item">
                  <b>{i.nome}</b>
                  {i.detalhes && <small>{i.detalhes}</small>}
                </td>
                <td className="r num" data-label="Quantidade">
                  {qtd(i.quantidade)} {i.unidade}
                </td>
                <td className="r num" data-label="Valor unitário">{brl(i.valor_unit)}</td>
                <td className="r num" data-label="Total">{brl(i.subtotal)}</td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
      <p style={{ textAlign: "right", margin: "12px 0 0" }}>
        {Number(p.frete) > 0 && (
          <>
            Frete {brl(p.frete)}
            {!p.frete_soma && " (não soma ao total)"} ·{" "}
          </>
        )}
        Total do pedido <b className="num">{brl(p.total)}</b>
      </p>
      <div className="sec">
        <h3>Condições de pagamento</h3>
        <p style={{ margin: "0 0 4px" }}>{p.forma_pagamento === "parcelado" ? "Parcelado" : "À vista"}</p>
        {p.parcelas.map((c) => (
          <p key={c.numero} className="muted" style={{ margin: 0 }}>
            {c.numero}ª parcela · {dataBRd(c.vencimento)} · {brl(c.valor)}
          </p>
        ))}
        {p.observacoes && <p style={{ whiteSpace: "pre-wrap" }}>{p.observacoes}</p>}
      </div>
      {p.fechado && <div className="note">Este pedido já foi recebido: a página é apenas para consulta.</div>}
      {aviso && (
        <div className="note warn" role="alert">
          {aviso}
        </div>
      )}
      <div className="fgrid g4" style={{ marginTop: 16 }}>
        <div className="f">
          <span>Previsão de entrega</span>
          <input type="date" value={previsao} disabled={enviando || p.fechado} onChange={(e) => setPrevisao(e.target.value)} aria-label="Previsão de entrega" />
        </div>
        <div className="f s2">
          <span>Observações</span>
          <input value={obs} disabled={enviando || p.fechado} maxLength={1000} onChange={(e) => setObs(e.target.value)} placeholder="Algum ajuste, falta de item…" aria-label="Observações" />
        </div>
      </div>
      <div className="savebar" style={{ marginLeft: 0, marginTop: 20 }}>
        <span className="muted">{p.confirmado_em ? "Pedido já confirmado" : "Confirme o recebimento do pedido"}</span>
        <div className="actions">
          <a className="btn" href={`/v1/publico/pedidos-compra/${token}/pdf`} target="_blank" rel="noopener noreferrer" data-testid="baixar-pdf-pedido">
            <DownloadSimple className="ic" />
            Baixar PDF
          </a>
          <button className="btn primary" onClick={confirmar} disabled={enviando || p.fechado} data-testid="confirmar-pedido">
            {enviando ? "Confirmando…" : p.confirmado_em ? "Atualizar confirmação" : "Confirmar pedido"}
          </button>
        </div>
      </div>
    </div>
  );
}
