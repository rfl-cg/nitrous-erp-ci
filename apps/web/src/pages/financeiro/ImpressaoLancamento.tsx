import { Printer } from "@phosphor-icons/react";
import { useQuery } from "@tanstack/react-query";
import { useEffect, useState } from "react";
import { escolherDocumento, imprimirDocumento, modoToque } from "../../lib/documentos";
import { brl, formatDoc } from "../../lib/format";
import { api } from "../../lib/session";
import { Spinner } from "../../ui/ui";
import "../vendas/vendas.css";
import "./recibo.css";
import { dataBRd, STATUS } from "./comum";

type Modelo = "recibo" | "fatura";
type Tipo = "pagar" | "receber";

/** Recibo e fatura de um lançamento (FIN-01): /imprimir/recibo?tipo=receber&id=… Reaproveita a casca de impressão das vendas (.doc, .doc-bar). */
export function ImpressaoLancamento({ modelo }: { modelo: Modelo }) {
  const q = new URLSearchParams(location.search);
  const id = q.get("id") ?? "";
  const tipo: Tipo = q.get("tipo") === "pagar" ? "pagar" : "receber";
  const r = useQuery({
    queryKey: ["documento-lancamento", tipo, id, modelo],
    queryFn: () =>
      api.call(
        tipo === "pagar"
          ? api.client.GET("/financeiro/contas-a-pagar/{id}/documento", { params: { path: { id }, query: { modelo } } })
          : api.client.GET("/financeiro/contas-a-receber/{id}/documento", { params: { path: { id }, query: { modelo } } }),
      ),
    enabled: !!id,
    retry: false,
  });
  const [texto, setTexto] = useState<string | null>(null);
  const d = r.data;
  useEffect(() => {
    if (!d) return;
    document.title = `${modelo === "recibo" ? "Recibo" : "Fatura"} nº ${d.numero} · ${d.empresa}`;
    const t = setTimeout(() => {
      if (!modoToque() && modelo === "recibo") window.print();
    }, 300);
    return () => clearTimeout(t);
  }, [d, modelo]);
  if (r.isLoading) return <Spinner />;
  // nao-encontrado:ok mostra a mensagem da própria falha (rede, 500, 404); o texto só vale sem consulta (link sem id)
  const msgFalha = r.error instanceof Error ? r.error.message : "Documento não encontrado.";
  if (!d)
    return (
      <div className="pub">
        <div className="empty" data-testid="documento-erro">
          {msgFalha}
        </div>
      </div>
    );
  const receber = d.tipo === "receber";
  const parte = d.parte_nome || "—";
  const obs = texto ?? d.texto_padrao;
  const referente = `${d.descricao}${d.parcelas > 1 ? ` (parcela ${d.parcela}/${d.parcelas})` : ""}`;
  const ator = d.baixas[d.baixas.length - 1]?.ator_nome;
  const imprimir = () => (modoToque() ? escolherDocumento({ imprimir: () => window.print(), texto: window.location.href }) : imprimirDocumento());
  return (
    <div className="pub">
      <div className="doc-bar">
        <button className="btn primary" onClick={imprimir}>
          <Printer className="ic" />
          Imprimir ou salvar em PDF
        </button>
      </div>
      {modelo === "fatura" && (
        <div className="doc rec-obs no-print">
          <label>
            Observações impressas na fatura
            <textarea rows={3} maxLength={2000} value={obs} onChange={(e) => setTexto(e.target.value)} data-testid="fatura-texto" />
          </label>
          <small>Começa com o texto padrão das configurações financeiras; a mudança vale só para esta impressão.</small>
        </div>
      )}
      <article className="doc rec" data-testid={`documento-${modelo}`}>
        <div className="cab">
          {d.logo && <img src={d.logo} alt="Logomarca da empresa" style={{ maxWidth: 160, maxHeight: 70, objectFit: "contain" }} />}
          <div>
            <h1>{d.empresa}</h1>
            <small>{d.loja_nome}</small>
            {d.loja_cnpj && <small>CNPJ {formatDoc(d.loja_cnpj)}</small>}
          </div>
          <div style={{ textAlign: "right" }}>
            <h1>
              {modelo === "recibo" ? "Recibo" : "Fatura"} nº {d.numero}
            </h1>
            <small>Emitido em {dataBRd(d.emitido_em)}</small>
          </div>
        </div>
        {modelo === "recibo" ? (
          <>
            <p className="rec-valor" data-testid="recibo-valor">
              {brl(d.valor_recibo)}
            </p>
            <p className="rec-texto">
              {receber ? "Recebemos de " : "Pagamos a "}
              <b>{parte}</b>
              {d.parte_documento && <> ({formatDoc(d.parte_documento)})</>} a quantia de <b data-testid="recibo-extenso">{d.valor_extenso}</b>, referente a {referente}.
            </p>
            <h2>Pagamento</h2>
            {/* UI-06: tabela larga rola dentro dela mesma no celular, sem estourar a página */}
            <div className="doc-rolagem">
            <table aria-label="Pagamento">
              <thead>
                <tr>
                  <th>Data</th>
                  <th>{receber ? "Forma de recebimento" : "Forma de pagamento"}</th>
                  <th>Conta</th>
                  <th className="r">Valor</th>
                </tr>
              </thead>
              <tbody>
                {d.baixas.map((b) => (
                  <tr key={`${b.data}-${b.valor}-${b.conta_nome}`}>
                    <td>{dataBRd(b.data)}</td>
                    <td>{b.forma_nome || "—"}</td>
                    <td>{b.conta_nome || "—"}</td>
                    <td className="r">{brl(b.valor)}</td>
                  </tr>
                ))}
              </tbody>
            </table>
            </div>
            <div className="tot">
              <div className="g">
                <span>Total {receber ? "recebido" : "pago"}</span>
                <span>{brl(d.valor_recibo)}</span>
              </div>
            </div>
            <div className="rec-assina">
              <div>
                <span className="linha" />
                {receber ? "Recebido por" : "Pago por"}: {ator || d.loja_nome}
              </div>
              <div>
                <span className="linha" />
                {parte}
              </div>
            </div>
            <small className="rec-data">
              {d.loja_nome}, {dataBRd(d.data_quitacao)}
            </small>
          </>
        ) : (
          <>
            <h2>Cliente</h2>
            <div>
              <b>{parte}</b>
              {d.parte_documento && <> · {formatDoc(d.parte_documento)}</>}
            </div>
            <h2>Cobrança</h2>
            {/* UI-06: tabela larga rola dentro dela mesma no celular, sem estourar a página */}
            <div className="doc-rolagem">
            <table aria-label="Cobrança">
              <thead>
                <tr>
                  <th>Descrição</th>
                  <th>Vencimento</th>
                  <th>Situação</th>
                  <th className="r">Valor</th>
                </tr>
              </thead>
              <tbody>
                {d.parcelas_grupo.length > 1 ? (
                  d.parcelas_grupo.map((p) => (
                    <tr key={p.id}>
                      <td>
                        {d.descricao} ({p.parcela}/{d.parcelas})
                      </td>
                      <td>{dataBRd(p.vencimento)}</td>
                      <td>{STATUS[p.status]?.rotulo ?? p.status}</td>
                      <td className="r">{brl(p.valor)}</td>
                    </tr>
                  ))
                ) : (
                  <tr>
                    <td>{referente}</td>
                    <td>{dataBRd(d.vencimento)}</td>
                    <td>{STATUS[d.status]?.rotulo ?? d.status}</td>
                    <td className="r">{brl(d.valor)}</td>
                  </tr>
                )}
              </tbody>
            </table>
            </div>
            <div className="tot">
              <div>
                <span>Valor</span>
                <span>{brl(d.valor)}</span>
              </div>
              {Number(d.valor_pago) > 0 && (
                <div>
                  <span>Já recebido</span>
                  <span>− {brl(d.valor_pago)}</span>
                </div>
              )}
              <div className="g">
                <span>A pagar</span>
                <span data-testid="fatura-saldo">{brl(d.saldo)}</span>
              </div>
            </div>
            <p className="rec-texto">
              Valor por extenso: <b>{d.valor_extenso}</b>.
            </p>
            {obs && (
              <>
                <h2>Observações</h2>
                <p className="obs" data-testid="fatura-obs">
                  {obs}
                </p>
              </>
            )}
          </>
        )}
      </article>
    </div>
  );
}
