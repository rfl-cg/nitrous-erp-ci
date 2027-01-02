import { useState } from "react";
import { get } from "../api";
import { data, dataHora, hora } from "../format";
import { Card, Chip, Estado, Icone, Vazio, useCarga, type Tom } from "../ui";
import type { EstadoLote, Lote, Publicacao, Publicacoes, QuadroLotes } from "./lotes.tipos";
import "./lotes.css";

const ESTADO: Record<EstadoLote, { rotulo: string; tom: Tom }> = {
  planejado: { rotulo: "Planejado", tom: "" },
  em_construcao: { rotulo: "Em construção", tom: "info" },
  em_revisao: { rotulo: "Em revisão", tom: "info" },
  em_teste: { rotulo: "Em teste", tom: "info" },
  aguardando_publicacao: { rotulo: "Aguardando publicação", tom: "warn" },
  publicado: { rotulo: "Publicado", tom: "ok" },
};
const ETAPAS = ["Construção", "Revisão", "Testes", "Publicação"];
const ETAPA_DE: Partial<Record<EstadoLote, number>> = { em_construcao: 0, em_revisao: 1, em_teste: 2, aguardando_publicacao: 3 };
const PUBLICADOS_VISIVEIS = 5;
const POR_PAGINA = 10;

// Data sem hora («AAAA-MM-DD»): o meio-dia evita que o fuso mude o dia (e o ano, na virada).
const dia = (ymd: string) => data(`${ymd}T12:00:00-03:00`);
const pacotes = (l: Lote) => (l.pacotes_total === 0 ? "Pacotes não informados" : `${l.pacotes_prontos} de ${l.pacotes_total} ${l.pacotes_total === 1 ? "pacote concluído" : "pacotes concluídos"}`);
const detalhes = (l: Lote) => [pacotes(l), l.previsao ? `Previsão: ${dia(l.previsao)}` : "", l.falta ? `Pendências: ${l.falta}` : ""].filter(Boolean).join(" · ");

export function LotesTela() {
  const quadro = useCarga(() => get<QuadroLotes>("/plataforma/lotes"), [], 60_000);
  return (
    <section className="scr lotes" aria-labelledby="h-lotes">
      <div className="page-head">
        <h1 id="h-lotes">Lotes e publicações</h1>
      </div>
      <Estado c={quadro} linhas={4}>{(q) => <Quadro q={q} />}</Estado>
      <Historico />
    </section>
  );
}

function Quadro({ q }: { q: QuadroLotes }) {
  if (!q.configurado)
    return (
      <Card titulo="Quadro de lotes">
        <Vazio titulo="Quadro de lotes não configurado" texto={`Informe ${q.falta.join(" e ")} no servidor para acompanhar os lotes. O histórico de publicações funciona sem essa configuração.`} />
      </Card>
    );
  return (
    <>
      {q.disponivel ? null : (
        <div className="err-box" role="status">
          <Icone nome="alert" />
          <span>
            {q.problema}
            {q.tentar_apos ? ` Nova tentativa a partir das ${hora(q.tentar_apos)}.` : ""}
            {q.placar && q.lido_em ? ` O quadro abaixo é o da leitura de ${dataHora(q.lido_em)}.` : ""}
          </span>
        </div>
      )}
      {q.placar ? <Lotes placar={q.placar} /> : null}
    </>
  );
}

function Lotes({ placar }: { placar: NonNullable<QuadroLotes["placar"]> }) {
  const [todos, setTodos] = useState(false);
  const andamento = placar.lotes.filter((l) => ETAPA_DE[l.estado] !== undefined).sort((a, b) => a.numero - b.numero);
  const planejados = placar.lotes.filter((l) => l.estado === "planejado").sort((a, b) => a.numero - b.numero);
  const publicados = placar.lotes.filter((l) => l.estado === "publicado").sort((a, b) => b.numero - a.numero);
  return (
    <>
      <p className="note">
        Quadro atualizado em {dataHora(placar.atualizado_em)}
        {placar.previsao ? ` · Previsão geral: ${dia(placar.previsao)}` : ""}
      </p>
      {placar.lotes.length === 0 ? (
        <Card titulo="Quadro de lotes"><Vazio titulo="Nenhum lote no quadro" texto="Os lotes aparecem aqui quando o arquivo do quadro os informar." /></Card>
      ) : null}
      {andamento.map((l) => (
        <Card key={l.numero} titulo={`Lote ${l.numero} · ${l.titulo}`} acao={<Chip tom={ESTADO[l.estado].tom}>{ESTADO[l.estado].rotulo}</Chip>}>
          <Etapas lote={l} />
          <p className="note">{detalhes(l)}</p>
        </Card>
      ))}
      {planejados.length || publicados.length ? (
        <div className="grid">
          {planejados.length ? (
            <Card classe={publicados.length ? "s6" : "s12"} titulo="Lotes planejados" plano>
              <Lista lotes={planejados} />
            </Card>
          ) : null}
          {publicados.length ? (
            <Card classe={planejados.length ? "s6" : "s12"} titulo="Lotes publicados" plano>
              <Lista lotes={todos ? publicados : publicados.slice(0, PUBLICADOS_VISIVEIS)} />
              {publicados.length > PUBLICADOS_VISIVEIS ? (
                <div className="lotes-mais">
                  <button className="btn sm" aria-expanded={todos} onClick={() => setTodos(!todos)}>
                    {todos ? "Exibir somente os mais recentes" : `Exibir os ${publicados.length} lotes publicados`}
                  </button>
                </div>
              ) : null}
            </Card>
          ) : null}
        </div>
      ) : null}
    </>
  );
}

function Etapas({ lote }: { lote: Lote }) {
  const atual = ETAPA_DE[lote.estado] ?? 0;
  return (
    <ol className="lote-etapas" aria-label={`Etapas do lote ${lote.numero}`}>
      {ETAPAS.map((nome, i) => (
        <li key={nome} className={i < atual ? "ok" : i === atual ? "on" : ""} aria-current={i === atual ? "step" : undefined}>
          <span>{nome}</span>
          <small>{i < atual ? "Concluída" : i > atual ? "Pendente" : lote.estado === "aguardando_publicacao" ? "Aguardando" : "Em andamento"}</small>
        </li>
      ))}
    </ol>
  );
}

function Lista({ lotes }: { lotes: Lote[] }) {
  return (
    <ul className="list">
      {lotes.map((l) => (
        <li className="li" key={l.numero}>
          <div className="mid">
            <b>Lote {l.numero} · {l.titulo}</b>
            <span>{detalhes(l)}</span>
          </div>
        </li>
      ))}
    </ul>
  );
}

function Historico() {
  const [pagina, setPagina] = useState(1);
  const c = useCarga(() => get<Publicacoes>(`/plataforma/publicacoes?pagina=${pagina}&por_pagina=${POR_PAGINA}`), [pagina]);
  return (
    <Card titulo="Histórico de publicações" sub="registrado a cada nova versão do servidor" plano>
      <Estado c={c} linhas={4}>{(h) =>
        h.total === 0 ? (
          <div className="lotes-mais"><Vazio titulo="Nenhuma publicação registrada" texto="A próxima versão publicada no servidor aparece aqui." /></div>
        ) : (
          <>
            <div className="tw stack">
              <table className="tbl-cards">
                <thead><tr><th>Versão</th><th>Publicada em</th><th>Versão do banco de dados</th><th>Situação</th></tr></thead>
                <tbody>{h.itens.map((p) => <Linha key={p.versao} p={p} />)}</tbody>
              </table>
            </div>
            <div className="pager">
              <span className="grow num">Página {h.pagina} de {Math.max(1, Math.ceil(h.total / h.por_pagina))} · {h.total} {h.total === 1 ? "publicação" : "publicações"}</span>
              <button className="btn sm" disabled={h.pagina <= 1} onClick={() => setPagina(h.pagina - 1)}>Anterior</button>
              <button className="btn sm" disabled={h.pagina * h.por_pagina >= h.total} onClick={() => setPagina(h.pagina + 1)}>Próxima</button>
            </div>
          </>
        )
      }</Estado>
    </Card>
  );
}

// o servidor grava o nome técnico do ambiente
const AMBIENTES: Record<string, string> = {
  prod: "Produção", production: "Produção",
  staging: "Homologação", homolog: "Homologação", homologacao: "Homologação",
  dev: "Desenvolvimento", development: "Desenvolvimento",
};

function Linha({ p }: { p: Publicacao }) {
  const curto = p.versao.slice(0, 8);
  const sub = [p.titulo ? `Versão ${curto}` : "", p.ambiente ? `Ambiente: ${AMBIENTES[p.ambiente] ?? p.ambiente}` : ""].filter(Boolean).join(" · ");
  return (
    <tr>
      <td className="versao">
        {p.link ? (
          <a href={p.link} target="_blank" rel="noreferrer" title="Abrir no GitHub">{p.titulo}</a>
        ) : (
          <b className={p.titulo ? "" : "mono"}>{p.titulo || curto}</b>
        )}
        {sub ? <span className="sub">{sub}</span> : null}
      </td>
      <td data-l="Publicada em" className="num">{dataHora(p.primeira_subida)}</td>
      <td data-l="Versão do banco de dados" className="mono quebra">{p.migration || "—"}</td>
      <td data-l="Situação"><Chip tom={p.no_ar ? "ok" : ""}>{p.no_ar ? "Em produção" : "Substituída"}</Chip></td>
    </tr>
  );
}
