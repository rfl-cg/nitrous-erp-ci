import { useEffect, useState } from "react";
import { get, post } from "../api";
import { dataHora, num } from "../format";
import { Card, Chip, Estado, Kpi, Vazio, useCarga, useToast, type Tom } from "../ui";
import type { AtualizacoesPagina, Componente, Gravidade, MotivoAtualizacao, Risco } from "./atualizacoes.tipos";
import { ModalMotivo } from "./motivo";
import "./atualizacoes.css";

// CD-24: versões novas e falhas conhecidas do que o sistema utiliza. Daqui nada é atualizado: «Pedir atualização» abre a issue.

const SEGMENTOS = [["", "Todas"], ["seguranca", "Segurança"], ["servidor", "Servidor"], ["interface", "Interface"]] as const;
const MOTIVO: Record<Exclude<MotivoAtualizacao, "">, { rotulo: string; tom: Tom }> = {
  seguranca: { rotulo: "Segurança", tom: "warn" }, correcoes: { rotulo: "Correções", tom: "info" },
  recursos: { rotulo: "Recursos novos", tom: "" }, maior: { rotulo: "Versão maior", tom: "" },
};
const RISCO: Record<Exclude<Risco, "">, { rotulo: string; texto: string }> = {
  baixo: { rotulo: "Baixo", texto: "apenas correções" }, medio: { rotulo: "Médio", texto: "testar antes de publicar" }, alto: { rotulo: "Alto", texto: "exige lote próprio" },
};
const SEM_VERSOES = "versões ainda não conferidas";
const GRAVIDADE: Record<Gravidade, string> = { "": "não informada", baixa: "baixa", moderada: "moderada", alta: "alta", critica: "crítica" };

// filtro e página ficam no endereço (#atualizacoes?filtro=seguranca), para recarregar no mesmo recorte
function doEndereco() {
  const p = new URLSearchParams(location.hash.split("?")[1] ?? "");
  const filtro = SEGMENTOS.find(([v]) => v === p.get("filtro"))?.[0] ?? "";
  return { filtro, pagina: Math.max(1, Math.floor(Number(p.get("pagina"))) || 1) };
}

export function AtualizacoesTela() {
  const [filtro, setFiltro] = useState<string>(() => doEndereco().filtro);
  const [pagina, setPagina] = useState(() => doEndereco().pagina);
  const [pedindo, setPedindo] = useState<Componente | null>(null);
  const toast = useToast();
  const c = useCarga(() => {
    const p = new URLSearchParams({ pagina: String(pagina), por_pagina: "25" });
    if (filtro) p.set("filtro", filtro);
    return get<AtualizacoesPagina>("/plataforma/atualizacoes?" + p);
  }, [filtro, pagina]);
  useEffect(() => {
    const p = new URLSearchParams();
    if (filtro) p.set("filtro", filtro);
    if (pagina > 1) p.set("pagina", String(pagina));
    history.replaceState(null, "", p.size ? "#atualizacoes?" + p : "#atualizacoes");
  }, [filtro, pagina]);

  return (
    <section className="scr atu" aria-labelledby="h-atualizacoes">
      <div className="page-head">
        <div>
          <h1 id="h-atualizacoes">Atualizações</h1>
          <p className="note">Versões novas do que o sistema utiliza, com o risco de cada atualização.</p>
        </div>
      </div>
      <Estado c={c} linhas={6}>{(l) => {
        if (!l.ativo) {
          return <Card><Vazio titulo="Conferência de versões desativada" texto="Ative a variável NITROUS_CONSOLE_VERSOES no servidor. Com a conferência ativa, o nome e a versão de cada componente são consultados nos registros públicos, uma vez por dia." /></Card>;
        }
        const fora = l.fontes.filter((f) => !f.disponivel);
        const r = l.resumo;
        // sem a conferência de falhas não há como afirmar que não existem
        const semFalhas = r.falhas_sem_conferencia;
        const falhasDesconhecidas = !r.falhas_seguranca && semFalhas > 0;
        const notaDeFalhas = r.falhas_seguranca
          ? `gravidade máxima: ${GRAVIDADE[r.pior_gravidade]}` + (semFalhas ? `; ${num(semFalhas)} sem conferência de falhas` : "")
          : !semFalhas
            ? `nenhuma falha conhecida${r.falhas_conferidas_em ? `, conferidas em ${dataHora(r.falhas_conferidas_em)}` : ""}`
            : r.falhas_conferidas_em
              ? `${num(semFalhas)} sem conferência de falhas`
              : "falhas de segurança ainda não conferidas";
        return (
          <>
            {fora.length ? (
              <ul className="note atu-fontes" role="status">
                {fora.map((f) => (
                  <li key={f.codigo}>
                    <Chip tom="warn">Sem resposta</Chip> {f.nome}: {f.atualizado_em ? `última conferência completa em ${dataHora(f.atualizado_em)}` : "nenhuma conferência completa até agora"}.
                  </li>
                ))}
              </ul>
            ) : null}
            {!r.conferido_em && !r.falhas_seguranca ? (
              <Card><Vazio titulo={fora.length ? "Versões indisponíveis" : "Primeira conferência pendente"} texto="A conferência é diária. As versões aparecem nesta tela após a primeira resposta dos registros públicos." /></Card>
            ) : (
              <>
                <div className="grid kpis">
                  <Kpi rotulo="Componentes com falha de segurança" valor={falhasDesconhecidas ? "—" : num(r.falhas_seguranca)} sub={notaDeFalhas} />
                  <Kpi rotulo="Correções recomendadas" valor={r.conferido_em ? num(r.recomendadas) : "—"} sub={r.conferido_em ? "podem entrar no próximo lote" : SEM_VERSOES} />
                  <Kpi rotulo="Atualizações sem urgência" valor={r.conferido_em ? num(r.sem_urgencia) : "—"} sub={r.conferido_em ? "recursos novos e versões maiores" : SEM_VERSOES} />
                  <Kpi rotulo="Componentes em dia" valor={r.conferido_em ? num(r.em_dia) : "—"} unidade={`de ${num(r.total)}`} sub={!r.conferido_em ? SEM_VERSOES : `conferidos em ${dataHora(r.conferido_em)}${r.sem_comparacao ? `; ${num(r.sem_comparacao)} sem número de versão para comparar` : ""}`} />
                </div>
                <div className="card">
                  <div className="card-h"><h2>Atualizações disponíveis</h2></div>
                  <div className="toolbar">
                    <div className="seg atu-seg" role="group" aria-label="Filtro de atualizações">
                      {SEGMENTOS.map(([v, rotulo]) => <button key={v} type="button" aria-pressed={filtro === v} onClick={() => { setFiltro(v); setPagina(1); }}>{rotulo}</button>)}
                    </div>
                    <span className="muted num" aria-live="polite">{num(l.total)} {l.total === 1 ? "componente" : "componentes"}</span>
                  </div>
                  {l.itens.length === 0 ? (
                    <div className="card-b">
                      <Vazio {...vazio(l.total, filtro, semFalhas, r.total - r.em_dia - (r.sem_comparacao ?? 0), r.sem_comparacao ?? 0)}>
                        {l.total ? <button className="btn sm" onClick={() => setPagina(1)}>Voltar à primeira página</button> : null}
                      </Vazio>
                    </div>
                  ) : (
                    <>
                      <div className="tw stack">
                        <table className="tbl-cards">
                          <thead><tr><th>Componente</th><th>Versão atual</th><th>Versão nova</th><th>Motivo</th><th>Risco</th><th className="r">Ação</th></tr></thead>
                          <tbody>{l.itens.map((i) => <Linha key={i.ecossistema + i.nome} i={i} pedir={() => setPedindo(i)} />)}</tbody>
                        </table>
                      </div>
                      <div className="pager">
                        <span className="grow num">Página {l.pagina} de {Math.max(1, Math.ceil(l.total / l.por_pagina))}</span>
                        <button className="btn sm" disabled={l.pagina <= 1} onClick={() => setPagina(l.pagina - 1)}>Anterior</button>
                        <button className="btn sm" disabled={l.pagina * l.por_pagina >= l.total} onClick={() => setPagina(l.pagina + 1)}>Próxima</button>
                      </div>
                    </>
                  )}
                </div>
              </>
            )}
          </>
        );
      }}</Estado>
      {pedindo ? (
        <ModalMotivo
          id="m-atualizacao"
          titulo="Pedir atualização"
          texto={`Abre uma issue no GitHub para atualizar ${pedindo.titulo} de ${pedindo.atual} para ${pedindo.nova}. Nada é alterado no sistema neste momento.`}
          botao="Abrir issue de atualização"
          fechar={() => setPedindo(null)}
          aoConfirmar={async (motivo) => {
            const r = await post<{ issue: number }>("/plataforma/atualizacoes/pedidos", { ecossistema: pedindo.ecossistema, nome: pedindo.nome, versao: pedindo.nova, motivo });
            setPedindo(null);
            toast(`Issue nº ${r.issue} aberta`);
            c.recarregar();
          }}
        />
      ) : null}
    </section>
  );
}

// o texto da lista vazia: com falhas por conferir ou componente sem confirmação, não afirma que está tudo em dia
function vazio(total: number, filtro: string, semFalhas: number, semConfirmacao: number, semComparacao: number) {
  if (total) return { titulo: "Página sem componentes", texto: "A lista foi alterada desde a última leitura." };
  if (semFalhas && (filtro === "" || filtro === "seguranca")) {
    return { titulo: "Falhas de segurança ainda não conferidas", texto: "Não há atualização a listar, mas as falhas de segurança de parte dos componentes ainda não foram conferidas." };
  }
  if (!filtro && semConfirmacao > 0) {
    return { titulo: "Conferência de versões incompleta", texto: `Não há atualização a listar, mas ${num(semConfirmacao)} ${semConfirmacao === 1 ? "componente não foi confirmado" : "componentes não foram confirmados"} na última conferência.` };
  }
  return filtro
    ? { titulo: "Nenhuma atualização neste filtro", texto: "Selecione outro filtro para ver os demais componentes." }
    : { titulo: "Nenhuma atualização disponível", texto: semComparacao ? "Os componentes com número de versão estão em dia." : "Os componentes conferidos estão em dia." };
}

function Linha({ i, pedir }: { i: Componente; pedir: () => void }) {
  const motivo = i.motivo ? MOTIVO[i.motivo] : null;
  const grave = i.gravidade === "alta" || i.gravidade === "critica";
  return (
    <tr data-componente={i.nome}>
      <td>
        <a className="atu-nome" href={i.link} target="_blank" rel="noreferrer">{i.titulo}<span className="sr"> (versões publicadas, abre em nova aba)</span></a>
        <span className="sub">{i.descricao}</span>
        {i.falhas.length ? (
          <span className="atu-falhas">
            {i.falhas.map((f) => <a key={f} href={"https://osv.dev/vulnerability/" + encodeURIComponent(f)} target="_blank" rel="noreferrer">{f}<span className="sr"> (abre em nova aba)</span></a>)}
          </span>
        ) : null}
      </td>
      <td data-l="Versão atual" className="num">{i.atual}</td>
      <td data-l="Versão nova" className="num">{i.nova || <span className="muted">{i.conferido_em ? "Sem versão nova publicada" : "Versão nova ainda não conferida"}</span>}</td>
      <td data-l="Motivo">
        {motivo ? <Chip tom={i.motivo === "seguranca" && grave ? "bad" : motivo.tom}>{motivo.rotulo}</Chip> : null}
        {i.motivo === "seguranca" ? <span className="sub">gravidade {GRAVIDADE[i.gravidade]}</span> : null}
      </td>
      <td data-l="Risco">{i.risco ? <>{RISCO[i.risco].rotulo}<span className="sub">{RISCO[i.risco].texto}</span></> : <span className="muted">—</span>}</td>
      <td className="r">
        {i.issue ? (i.issue_link
          ? <a className="btn sm num" href={i.issue_link} target="_blank" rel="noreferrer">Issue nº {i.issue}<span className="sr"> (abre em nova aba)</span></a>
          : <span className="num">Issue nº {i.issue}</span>) : i.nova ? (
          <button className={`btn sm${i.motivo === "seguranca" ? " primary" : ""}`} aria-label={`Pedir atualização de ${i.titulo}`} onClick={pedir}>Pedir atualização</button>
        ) : null}
      </td>
    </tr>
  );
}
