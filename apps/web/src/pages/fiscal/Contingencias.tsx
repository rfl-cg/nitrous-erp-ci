import { msgErroLocal } from "../../lib/erro";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { Link } from "@tanstack/react-router";
import { useState } from "react";
import { api, usePodeImprimir } from "../../lib/session";
import { dataHoraBR, contagem } from "../../lib/format";
import { ErroOpcoes } from "../../ui/ErroCarregar";
import { BotoesPagina } from "../../ui/Paginacao";

const POR_PAGINA = 10;

/** A fila de ação da NFC-e offline (65) e da NF-e emitida pelo servidor reserva (55): o que ainda exige alguém. */
/** `confirmar`: pergunta antes de transmitir (no celular o envio à Sefaz é sempre confirmado). */
export function Contingencias({ modelo, confirmar }: { modelo: 55 | 65; confirmar?: (numero: number, ambiente: number) => Promise<boolean> }) {
  const nfe = modelo === 55;
  const doc = nfe ? "NF-e" : "NFC-e";
  const chave = nfe ? "nfe-contingencias" : "nfce-contingencias";
  const qc = useQueryClient();
  const podeImp = usePodeImprimir()("fiscal.notas");
  const [page, setPage] = useState(1);
  const [busy, setBusy] = useState("");
  const [erro, setErro] = useState("");
  const [retorno, setRetorno] = useState("");
  const q = useQuery({
    queryKey: [chave, page],
    queryFn: () => {
      const opcoes = { params: { query: { page, per_page: POR_PAGINA } } };
      return nfe ? api.call(api.client.GET("/fiscal/nfe/contingencias", opcoes)) : api.call(api.client.GET("/fiscal/nfce/contingencias", opcoes));
    },
    refetchInterval: 15000,
  });
  const atualizar = () => {
    setBusy("");
    qc.invalidateQueries({ queryKey: [chave] });
    qc.invalidateQueries({ queryKey: ["fiscal-notas"] });
  };
  // a tentativa normal substituída não se transmite: só se consulta
  const consultar = async (id: string) => {
    setBusy(id);
    setErro("");
    setRetorno("");
    try {
      const c = await api.call(api.client.POST("/fiscal/nfe/{id}/consultar", { params: { path: { id } } }));
      setRetorno(`SEFAZ: ${c.motivo}`);
    } catch (e) {
      setErro(msgErroLocal(e, "Falha na consulta."));
    } finally {
      atualizar();
    }
  };
  const transmitir = async (id: string, numero: number, ambiente: number) => {
    if (confirmar && !(await confirmar(numero, ambiente))) return;
    setBusy(id);
    setErro("");
    try {
      const n = await api.call(
        api.client.POST("/fiscal/nfce/{id}/emitir", {
          params: { path: { id } },
        }),
      );
      if (n.status !== "autorizada") setErro(`NFC-e ${n.status}: ${n.motivo}`);
    } catch (e) {
      setErro(msgErroLocal(e, "Falha na transmissão."));
    } finally {
      atualizar();
    }
  };
  // sem pendência não aparece; se a lista nunca carregou, avisa em vez de sumir calada (TD-ERRO-LISTAS-c)
  if (!q.data?.total && !erro) return <ErroOpcoes q={q} oque={`as ${doc} em contingência`} />;
  return (
    <details
      className="card"
      data-testid={chave}
      style={nfe ? { marginBottom: 16 } : undefined}
      open={!!q.data?.items.some((n) => n.alerta || (nfe && n.duplicidade))}
    >
      <summary>{doc} em contingência: {contagem(q.data?.total ?? 0, "pendente", "pendentes")}</summary>
      {nfe ? (
        <p>
          A NF-e sem resposta precisa ser conferida na SEFAZ: o sistema consulta periodicamente e é possível consultar agora.
        </p>
      ) : (
        <p>
          Transmita{" "}
          {q.data?.items[0]?.prazo_regra ?? "em até 24 horas da emissão"}. Uma emissão normal autorizada também tenta
          transmitir a pendente mais antiga desta loja. Se a SEFAZ rejeitar o
          conteúdo, a nota permanece aqui: corrija o que for irregular (número e série não são alterados) e transmita novamente.
        </p>
      )}
      {erro && <p role="alert">{erro}</p>}
      {retorno && <p role="status">{retorno}</p>}
      {q.data?.items.map((n) => nfe ? (
        <div key={n.id}>
          <Link to="/fiscal/nfe/$id" params={{ id: n.id }}>
            NF-e nº {n.numero}
          </Link>{" "}
          {n.duplicidade ? (
            <strong role="alert">
              · Autorizada junto com a do servidor reserva: são duas NF-e. Cancele a que não acompanhou a mercadoria.
            </strong>
          ) : (
            <>
              · Sem resposta, confira{" "}
              <button className="btn" disabled={!!busy} onClick={() => consultar(n.id)}>
                {busy === n.id ? "Consultando…" : "Consultar"}
              </button>
            </>
          )}
        </div>
      ) : (
        <div key={n.id}>
          {podeImp ? (
            <a href={n.token ? `/nfe/danfe/${n.token}` : `/imprimir/danfe?modelo=65&ids=${n.id}`} target="_blank" rel="noreferrer">
              NFC-e nº {n.numero}
            </a>
          ) : (
            <span>NFC-e nº {n.numero}</span>
          )}{" "}
          {!n.duplicidade && (
            <span data-testid="nfce-contingencia-prazo">
              · Prazo: {dataHoraBR(n.prazo!)}{" "}
            </span>
          )}
          {n.alerta && (
            <strong role="alert"> · Prazo próximo ou vencido</strong>
          )}{" "}
          {n.duplicidade ? (
            <>
              <strong role="alert">
                Autorizada depois da substituição: a venda tem duas NFC-e
                autorizadas. Cancele a nota original por substituição (evento 110112).{" "}
              </strong>
              <Link
                to="/fiscal/nfce/$id"
                params={{ id: n.id }}
                className="btn"
              >
                Ver nota
              </Link>
            </>
          ) : n.status === "rejeitada" ? (
            <>
              <span role="alert">Rejeitada: {n.motivo}. </span>
              <Link
                to="/fiscal/nfce/$id/editar"
                params={{ id: n.id }}
                className="btn"
              >
                Corrigir
              </Link>
            </>
          ) : (
            <button
              className="btn"
              disabled={!!busy}
              onClick={() => transmitir(n.id, n.numero, n.ambiente)}
            >
              {busy === n.id ? "Transmitindo…" : "Transmitir"}
            </button>
          )}
        </div>
      ))}
      <BotoesPagina pagina={page} total={q.data?.total} tamanho={POR_PAGINA} paginar={setPage} meio={<span> Página {page} </span>} />
    </details>
  );
}
