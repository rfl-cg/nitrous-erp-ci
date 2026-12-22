import "./vendas/pesquisa-publica.css";
import "./publico-status.css";
import { useQuery } from "@tanstack/react-query";
import { useEffect, useState } from "react";
import { ehStatus } from "../lib/erro";
import { dataHoraBR } from "../lib/format";
import { FUSO_BRASILIA } from "../lib/datas";
import { chamarPublico, clientePublico } from "../lib/publico";
import { Spinner } from "../ui/ui";

/** Resposta mais velha que isto não mostra estado: é o mesmo prazo que a API usa para a própria verificação. */
const VALIDADE_MS = 3 * 60_000;

const ESTADOS = {
  operacional: { rotulo: "Operacional", classe: "s-ok" },
  degradado: { rotulo: "Instável", classe: "s-wait" },
  fora: { rotulo: "Fora do ar", classe: "s-cancel" },
  manutencao: { rotulo: "Em manutenção", classe: "s-info" },
} as const;

const quando = (iso: string | number) => dataHoraBR(new Date(iso).toISOString(), { tz: FUSO_BRASILIA });

/**
 * CD-19: status público da plataforma (sem login). Nunca mostra «operacional» com dado velho: se a consulta falha, se a resposta guardada
 * passou da validade ou se a verificação do servidor é antiga, os componentes somem e a página diz quando foi a última.
 */
export function PublicoStatus() {
  const q = useQuery({
    queryKey: ["status-publico"],
    queryFn: () => chamarPublico(clientePublico.GET("/publico/status", {})),
    retry: false,
    // sem rede o react-query pausaria a consulta e deixaria o último «operacional» na tela
    networkMode: "always",
    refetchInterval: 60_000,
    refetchOnWindowFocus: true,
  });
  const [agora, setAgora] = useState(() => Date.now());
  useEffect(() => {
    document.title = "Status · Nitrous";
    const t = setInterval(() => setAgora(Date.now()), 15_000);
    return () => clearInterval(t);
  }, []);

  if (q.isError && ehStatus(q.error, 404))
    return (
      <main className="pesquisa-pub">
        <div className="pesquisa-card" role="alert">
          <h1>Página de status indisponível.</h1>
          <p className="muted">Ela não está publicada neste momento.</p>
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

  const geral = falhou
    ? { texto: "Não conseguimos consultar o status agora.", classe: "dan" }
    : !componentes.length
      ? { texto: "Sem verificação recente. Não dá para afirmar como está agora.", classe: "war" }
      : componentes.every((c) => c.estado === "operacional")
        ? { texto: "Tudo funcionando normalmente.", classe: "suc" }
        : componentes.some((c) => c.estado === "fora")
          ? { texto: "Há um serviço fora do ar.", classe: "dan" }
          : componentes.some((c) => c.estado === "degradado")
            ? { texto: "Há instabilidade em parte do serviço.", classe: "war" }
            : { texto: "Manutenção em andamento.", classe: "war" };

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
          <button type="button" className="btn" onClick={() => void q.refetch()} aria-busy={q.isFetching}>Tentar de novo</button>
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
          {d?.verificado_em ? `Última verificação: ${quando(d.verificado_em)} (horário de Brasília).` : "Ainda não há verificação para mostrar."}
        </p>
        {lista("Acontecendo agora", emCurso)}
        {lista("Programado", programados)}
        {lista("Histórico dos últimos 90 dias", passados)}
        {d && !falhou && !abertos.length && !passados.length && <p className="muted">Nenhum incidente registrado nos últimos 90 dias.</p>}
      </div>
    </main>
  );
}
