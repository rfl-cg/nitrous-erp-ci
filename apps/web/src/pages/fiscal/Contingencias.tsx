import { msgErroLocal } from "../../lib/erro";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { Link } from "@tanstack/react-router";
import { useState } from "react";
import { api, usePodeImprimir } from "../../lib/session";
import { dataHoraBR, contagem } from "../../lib/format";
import { ErroOpcoes } from "../../ui/ErroCarregar";
import { BotoesPagina } from "../../ui/Paginacao";

const POR_PAGINA = 10;

export function Contingencias() {
  const qc = useQueryClient();
  const podeImp = usePodeImprimir()("fiscal.notas");
  const [page, setPage] = useState(1);
  const [busy, setBusy] = useState("");
  const [erro, setErro] = useState("");
  const q = useQuery({
    queryKey: ["nfce-contingencias", page],
    queryFn: () =>
      api.call(
        api.client.GET("/fiscal/nfce/contingencias", {
          params: { query: { page, per_page: POR_PAGINA } },
        }),
      ),
    refetchInterval: 15000,
  });
  const transmitir = async (id: string) => {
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
      setBusy("");
      qc.invalidateQueries({ queryKey: ["nfce-contingencias"] });
      qc.invalidateQueries({ queryKey: ["fiscal-notas"] });
    }
  };
  // sem pendência não aparece; se a lista nunca carregou, avisa em vez de sumir calada (TD-ERRO-LISTAS-c)
  if (!q.data?.total && !erro) return <ErroOpcoes q={q} oque="as NFC-e em contingência" />;
  return (
    <details
      className="card"
      data-testid="nfce-contingencias"
      open={!!q.data?.items.some((n) => n.alerta)}
    >
      <summary>NFC-e em contingência: {contagem(q.data?.total ?? 0, "pendente", "pendentes")}</summary>
      <p>
        Transmita{" "}
        {q.data?.items[0]?.prazo_regra ?? "em até 24 horas da emissão"}. Uma emissão normal autorizada também tenta
        transmitir a pendente mais antiga desta loja. Se a SEFAZ rejeitar o
        conteúdo, a nota continua aqui: corrija o que for irregular (número e
        série não mudam) e transmita de novo.
      </p>
      {erro && <p role="alert">{erro}</p>}
      {q.data?.items.map((n) => (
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
              · Prazo: {dataHoraBR(n.prazo)}{" "}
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
              onClick={() => transmitir(n.id)}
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
