import { type Schemas } from "@nitrous/api-client";
import { ArrowsClockwise, CheckCircle, DownloadSimple, ListChecks, Warning } from "@phosphor-icons/react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { msgErro } from "../../lib/erro";
import { dataHoraBR } from "../../lib/format";
import { api } from "../../lib/session";
import { TabelaResponsiva } from "../../ui/ListaCartoes";
import { AvisoAtualizar, ErroCarregar, erroDoDetalhe, estadoDaLista } from "../../ui/ErroCarregar";
import { Spinner, useConfirm, useToast } from "../../ui/ui";
import { useBaixarArquivo } from "../../ui/useBaixarArquivo";

type Conferencia = Schemas["Conferencia"];
type Linha = Schemas["LinhaConferencia"];

const ESTADO: Record<Linha["estado"], { txt: string; cls: string }> = {
  ok: { txt: "Confere", cls: "s-ok" },
  diferenca: { txt: "Diferença", cls: "s-cancel" },
  nao_conferido: { txt: "Não conferido", cls: "s-draft" },
};

/** MIG-02: conferência da migração (totais e valores da origem × Nitrous), com relatório e «Reprocessar só estes». */
export function ConferenciaMigracao({ rodando, concluidaEm }: { rodando: boolean; concluidaEm?: string | null }) {
  const toast = useToast();
  const qc = useQueryClient();
  const { confirm, node: confirmacao } = useConfirm();
  const [ocupado, setOcupado] = useState<string | null>(null);
  const [aberta, setAberta] = useState<string | null>(null);
  // a conferência automática sai logo depois do fim da execução: acompanha por um tempo
  const recente = !!concluidaEm && Date.now() - new Date(concluidaEm).getTime() < 3 * 60_000;
  const lista = useQuery({
    queryKey: ["gc-conferencias"],
    queryFn: () => api.call(api.client.GET("/migracao-gestaoclick/api/conferencias", { params: { query: { per_page: 8 } } })),
    refetchInterval: rodando || recente ? 3000 : false,
  });
  const itens = lista.data?.items ?? [];
  const estadoLista = estadoDaLista(lista, itens.length === 0);
  const idAtual = aberta ?? itens[0]?.id ?? null;
  const detalhe = useQuery({
    queryKey: ["gc-conferencia", idAtual],
    enabled: !!idAtual,
    queryFn: () => api.call(api.client.GET("/migracao-gestaoclick/api/conferencias/{id}", { params: { path: { id: idAtual! } } })),
  });

  const conferir = async () => {
    setOcupado("conferir");
    try {
      const c = await api.call(api.client.POST("/migracao-gestaoclick/api/conferencias", { body: {} }));
      setAberta(c.id);
      qc.invalidateQueries({ queryKey: ["gc-conferencias"] });
      toast(c.estado === "ok" ? "Tudo confere com a origem." : `${c.diferencas} conferência(s) com divergência.`, c.estado === "ok" ? undefined : "erro");
    } catch (e) {
      toast(msgErro(e, "Não foi possível conferir a migração."), "erro");
    } finally {
      setOcupado(null);
    }
  };

  const { baixar: baixarArquivo } = useBaixarArquivo();
  const baixar = (id: string, formato: "pdf" | "csv") =>
    baixarArquivo(`/migracao-gestaoclick/api/conferencias/${id}/relatorio?formato=${formato}`, { falha: "Não foi possível baixar o relatório." });

  const reprocessar = async (c: Conferencia) => {
    if (!(await confirm("Reprocessar só estes?", "A migração é executada novamente apenas para os recursos com divergência. Os dados corretos não são alterados e nada é duplicado.", "Reprocessar"))) return;
    setOcupado("reprocessar");
    try {
      await api.call(api.client.POST("/migracao-gestaoclick/api/conferencias/{id}/reprocessar", { params: { path: { id: c.id } } }));
      qc.invalidateQueries({ queryKey: ["gc-execucoes"] });
      toast("Reprocessamento iniciado. A conferência é executada automaticamente ao final.");
    } catch (e) {
      toast(msgErro(e, "Não foi possível reprocessar."), "erro");
    } finally {
      setOcupado(null);
    }
  };

  const c = detalhe.data;
  return (
    <section className="fsec reveal" aria-labelledby="gc-conferencia" data-testid="gc-conferencia">
      {confirmacao}
      <header>
        <h2 id="gc-conferencia">
          <ListChecks className="ic" /> Conferir a migração
        </h2>
        <p>Compara, recurso por recurso, o total no GestãoClick com o total no Nitrous, e confere o saldo do estoque por loja, as contas em aberto e os clientes ativos. É executada automaticamente ao final de cada migração.</p>
      </header>
      <div className="gc-acoes">
        <button className="btn primary" onClick={conferir} disabled={!!ocupado || rodando} data-testid="gc-conferir">
          <ListChecks className="ic" /> {ocupado === "conferir" ? "Conferindo no GestãoClick…" : "Conferir agora"}
        </button>
      </div>
      <AvisoAtualizar q={lista} />
      {estadoLista === "carregando" ? (
        <Spinner />
      ) : estadoLista === "erro" ? (
        <ErroCarregar q={lista} oque="as conferências" />
      ) : estadoLista === "vazio" ? (
        <p className="muted" data-testid="gc-conferencia-vazia">
          Ainda não há conferência. Ela aparece aqui ao final de uma migração.
        </p>
      ) : (
        <>
          <ul className="gc-conf-hist" aria-label="Histórico de conferências">
            {itens.map((x) => (
              <li key={x.id}>
                <button className={`gc-conf-item${x.id === idAtual ? " ativa" : ""}`} onClick={() => setAberta(x.id)} aria-pressed={x.id === idAtual} data-testid="gc-conferencia-item">
                  <span className={`status ${x.estado === "ok" ? "s-ok" : "s-cancel"}`}>{x.estado === "ok" ? "Confere" : `${x.diferencas} diferença(s)`}</span>
                  <span>{dataHoraBR(x.criado_em)}</span>
                  <small className="muted">
                    {x.automatica ? "automática (leve)" : x.criado_por_nome} · v{x.versao}
                  </small>
                </button>
              </li>
            ))}
          </ul>
          {detalhe.isPending ? <Spinner /> : erroDoDetalhe(detalhe) ? <ErroCarregar q={detalhe} oque="a conferência" /> : c && <ConferenciaDetalhe c={c} ocupado={ocupado} onBaixar={(f) => baixar(c.id, f)} onReprocessar={() => reprocessar(c)} />}
        </>
      )}
    </section>
  );
}

function ConferenciaDetalhe({ c, ocupado, onBaixar, onReprocessar }: { c: Conferencia; ocupado: string | null; onBaixar: (f: "pdf" | "csv") => void; onReprocessar: () => void }) {
  const contagens = c.linhas.filter((l) => l.tipo === "contagem");
  const valores = c.linhas.filter((l) => l.tipo === "valor");
  const reprocessavel = contagens.some((l) => l.estado === "diferenca");
  const comLista = c.linhas.filter((l) => l.divergencias.length > 0);
  return (
    <div className="gc-conf" data-testid="gc-conferencia-detalhe">
      <p className="gc-linha">
        <span className={`status ${c.estado === "ok" ? "s-ok" : "s-cancel"}`} data-testid="gc-conferencia-estado">
          {c.estado === "ok" ? (
            <>
              <CheckCircle className="ic sm" weight="fill" /> Todos os recursos conferem
            </>
          ) : (
            <>
              <Warning className="ic sm" /> {c.diferencas} {c.diferencas === 1 ? "recurso" : "recursos"} com divergência
            </>
          )}
        </span>
        <small className="muted">
          {dataHoraBR(c.criado_em)} · {c.automatica ? "automática, no fim da execução" : c.criado_por_nome} · versão {c.versao} da conferência
        </small>
      </p>
      {c.leve && (
        <p className="muted" data-testid="gc-conferencia-leve">
          Conferência simplificada (apenas contagens). «Conferir agora» executa a completa: lista os itens não importados e confere estoque e contas.
        </p>
      )}
      <TabelaLinhas titulo="Totais por recurso" linhas={contagens} />
      {valores.length > 0 && <TabelaLinhas titulo="Valores" linhas={valores} />}
      {comLista.length > 0 && (
        <div className="gc-divergencias" data-testid="gc-divergencias">
          <h3>Itens não importados e motivos</h3>
          {comLista.map((l) => (
            <details key={l.recurso} open={comLista.length === 1}>
              <summary>
                {l.titulo} <span className="muted">({l.divergencias.length})</span>
              </summary>
              <ul>
                {l.divergencias.slice(0, 50).map((d) => (
                  <li key={d.externo_id}>
                    <b>{d.externo_id}</b> {d.ref && <span>{d.ref}</span>}
                    <small className="muted gc-bloco">{d.motivo}</small>
                  </li>
                ))}
              </ul>
              {l.divergencias.length > 50 && <small className="muted">Mais {l.divergencias.length - 50} no relatório CSV.</small>}
            </details>
          ))}
        </div>
      )}
      <div className="gc-acoes">
        {c.tem_relatorio && (
          <>
            <button className="btn" onClick={() => onBaixar("pdf")} data-testid="gc-conferencia-pdf">
              <DownloadSimple className="ic" /> Relatório PDF
            </button>
            <button className="btn" onClick={() => onBaixar("csv")} data-testid="gc-conferencia-csv">
              <DownloadSimple className="ic" /> Planilha CSV
            </button>
          </>
        )}
        {reprocessavel && (
          <button className="btn primary" onClick={onReprocessar} disabled={!!ocupado} data-testid="gc-reprocessar">
            <ArrowsClockwise className="ic" /> {ocupado === "reprocessar" ? "Iniciando…" : "Reprocessar só estes"}
          </button>
        )}
      </div>
    </div>
  );
}

function TabelaLinhas({ titulo, linhas }: { titulo: string; linhas: Linha[] }) {
  return (
    <div className="table-wrap">
      {/* o título fica fora da <table>: a tabela vira cartões no celular e a legenda (<caption>) sumia no toque */}
      <p className="gc-conf-titulo">{titulo}</p>
      <TabelaResponsiva semEnvoltorioDesktop rotulo={titulo}>
        <table data-testid="gc-conferencia-tabela">
          <thead>
            <tr>
              <th>Conferência</th>
              <th className="num">No GestãoClick</th>
              <th className="num">No Nitrous</th>
              <th className="num">Diferença</th>
              <th className="num">Erros</th>
              <th>Estado</th>
            </tr>
          </thead>
          <tbody>
            {linhas.map((l) => (
              <tr key={l.recurso} data-estado={l.estado}>
                <td>
                  {l.titulo}
                  {l.ignorados > 0 && <small className="muted gc-bloco">{l.ignorados} sem dados a migrar</small>}
                  {l.observacao && <small className="muted gc-bloco">{l.observacao}</small>}
                </td>
                <td className="num">{l.origem}</td>
                <td className="num">{l.destino}</td>
                <td className="num">{l.diferenca}</td>
                <td className="num">{l.erros}</td>
                <td>
                  <span className={`status ${ESTADO[l.estado].cls}`}>{ESTADO[l.estado].txt}</span>
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      </TabelaResponsiva>
    </div>
  );
}
