import "./vendas/pesquisa-publica.css";
import "./publico-status.css";
import { useQuery } from "@tanstack/react-query";
import { useEffect } from "react";
import { useAgora } from "../lib/agora";
import { ehStatus } from "../lib/erro";
import { dataHoraBR } from "../lib/format";
import { FUSO_BRASILIA } from "../lib/datas";
import { chamarPublico, clientePublico } from "../lib/publico";
import { Spinner } from "../ui/ui";

/** Resposta mais velha que isto não mostra estado (a consulta se repete a cada 60 s; a API já descarta verificação com mais de 3 min). */
const VALIDADE_MS = 2 * 60_000;

const ESTADOS = {
  operacional: { rotulo: "Operacional", classe: "s-ok" },
  degradado: { rotulo: "Instável", classe: "s-wait" },
  fora: { rotulo: "Indisponível", classe: "s-cancel" },
  manutencao: { rotulo: "Em manutenção", classe: "s-info" },
  sem_informacao: { rotulo: "Sem informação", classe: "s-draft" },
} as const;

const quando = (iso: string | number) => dataHoraBR(new Date(iso).toISOString(), { tz: FUSO_BRASILIA });

/**
 * CD-19: status público da plataforma (sem login). Nunca mostra «operacional» com dado velho: se a consulta falha, se a resposta guardada
 * passou da validade ou se a verificação do servidor é antiga, os componentes somem e a página diz quando foi a última.
 */
export function PublicoStatus() {
  const q = useQuery({
    queryKey: ["status-publico"],
    // com prazo: uma consulta pendurada não deixa a página girando para sempre
    queryFn: () => chamarPublico(clientePublico.GET("/publico/status", { signal: AbortSignal.timeout(15_000) })),
    retry: false,
    // sem rede o react-query pausaria a consulta e deixaria o último «operacional» na tela
    networkMode: "always",
    refetchInterval: 60_000,
    refetchOnWindowFocus: true,
  });
  const agora = useAgora(15_000);
  useEffect(() => {
    document.title = "Status · Nitrous";
  }, []);

  if (q.isError && ehStatus(q.error, 404))
    return (
      <main className="pesquisa-pub">
        <div className="pesquisa-card" role="alert">
          <h1>Página de status indisponível.</h1>
          <p className="muted">A página não está publicada no momento.</p>
        </div>
      </main>
    );
  if (q.isPending) return <Spinner />;

  const d = q.data;
  const velha = !!d && agora - q.dataUpdatedAt > VALIDADE_MS;
  const falhou = q.isError;
  const componentes = d && !falhou && !velha ? d.componentes : [];
  const abertos = d?.incidentes.filter((i) => !i.fim) ?? [];
  const programados = abertos.filter((i) => Date.parse(i.inicio) > agora);
  const emCurso = abertos.filter((i) => Date.parse(i.inicio) <= agora);
  const passados = d?.incidentes.filter((i) => i.fim) ?? [];

  // o título junta os componentes e os incidentes em andamento (um incidente num componente que não está na lista também conta)
  const sinais = new Set<string>([...componentes.map((c) => c.estado), ...emCurso.map((i) => i.impacto)]);
  const geral = falhou
    ? { texto: "Não foi possível consultar o status.", classe: "dan" }
    : !componentes.length
      ? { texto: "Sem verificação recente. Não é possível afirmar a situação atual.", classe: "war" }
      : sinais.has("fora")
        ? { texto: "Há um serviço indisponível.", classe: "dan" }
        : sinais.has("degradado")
          ? { texto: "Há instabilidade em parte do serviço.", classe: "war" }
          : sinais.has("manutencao")
            ? { texto: "Manutenção em andamento.", classe: "war" }
            : sinais.has("sem_informacao")
              ? { texto: "Não é possível confirmar todos os serviços no momento.", classe: "war" }
              : { texto: "Todos os serviços estão operacionais.", classe: "suc" };

  const lista = (titulo: string, itens: NonNullable<typeof d>["incidentes"]) =>
    itens.length ? (
      <section className="st-bloco" aria-label={titulo}>
        <h2>{titulo}</h2>
        {itens.map((i) => (
          <article className="st-incidente" key={`${i.inicio}-${i.titulo}`}>
            <h3>{i.titulo}</h3>
            <p className="st-meta">
              {i.tipo === "manutencao" ? "Manutenção" : "Incidente"} · {i.componentes.join(", ")} · início em {quando(i.inicio)}
              {i.fim ? ` · encerrado em ${quando(i.fim)}` : ""}
            </p>
            <ol>
              {[...i.atualizacoes].reverse().map((a) => (
                <li key={a.em}>
                  <time dateTime={a.em}>{quando(a.em)}</time>
                  <p>{a.texto}</p>
                </li>
              ))}
            </ol>
          </article>
        ))}
      </section>
    ) : null;

  return (
    <main className="pesquisa-pub">
      <div className="pesquisa-card st-card">
        <span className="pesquisa-marca">Nitrous</span>
        <h1>Status do serviço</h1>
        <div className={`st-geral ${geral.classe}`} role="status" data-testid="status-geral">{geral.texto}</div>
        {falhou && (
          <button type="button" className="btn" onClick={() => void q.refetch()} aria-busy={q.isFetching}>Tentar novamente</button>
        )}
        {componentes.length > 0 && (
          <ul className="st-componentes">
            {componentes.map((c) => (
              <li key={c.id} data-testid={`status-${c.id}`}>
                <span>{c.nome}</span>
                <span className={`status ${ESTADOS[c.estado].classe}`}>{ESTADOS[c.estado].rotulo}</span>
              </li>
            ))}
          </ul>
        )}
        <p className="st-meta" data-testid="status-verificado">
          {d?.verificado_em ? `Última verificação: ${quando(d.verificado_em)} (horário de Brasília).` : "Ainda não há verificação registrada."}
        </p>
        {lista("Ocorrências em andamento", emCurso)}
        {lista("Programado", programados)}
        {lista("Histórico dos últimos 90 dias", passados)}
        {d && !falhou && !abertos.length && !passados.length && <p className="muted">Nenhum incidente registrado nos últimos 90 dias.</p>}
      </div>
    </main>
  );
}
