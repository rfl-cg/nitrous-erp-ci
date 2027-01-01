import { useEffect, useRef, useState } from "react";
import { ApiError, get, post, put } from "../api";
import { dec, diaCurto, num, relativo } from "../format";
import { Card, Chip, Estado, Grafico, Kpi, Vazio, useCarga, useDebounce, useToast, type Tom } from "../ui";
import type { IssueCriada, IssueItem, IssueOrigem, IssuePrioridade, IssueSituacao, IssuesPagina, IssuesRegras, IssueTipo } from "./issues.tipos";
import { Ficha, VerImagem } from "./melhorias";
import { ModalMotivo } from "./motivo";
import "./issues.css";

// CD-47: erros, funções novas e atualizações numa lista só (issues do GitHub). Daqui só se abre issue e se liga a regra do Sentry:
// comentar, etiquetar e encerrar é no GitHub.

const TIPO: Record<IssueTipo, string> = { erro: "Erro", funcao: "Função nova", atualizacao: "Atualização", outro: "Outro" };
const ORIGEM: Record<IssueOrigem, string> = { sentry: "Sentry", ideia: "Ideia", revisao: "Revisão", verificacao: "Verificação", outra: "Outra" };
const PRIORIDADE: Record<Exclude<IssuePrioridade, "">, { rotulo: string; tom: Tom }> = {
  alta: { rotulo: "Alta", tom: "bad" }, media: { rotulo: "Média", tom: "warn" }, baixa: { rotulo: "Baixa", tom: "" },
};
export const SITUACAO: Record<IssueSituacao, { rotulo: string; tom: Tom }> = {
  nova: { rotulo: "Nova", tom: "info" }, em_construcao: { rotulo: "Em construção", tom: "warn" }, em_producao: { rotulo: "Em produção", tom: "ok" }, fechada: { rotulo: "Fechada", tom: "" },
};
const SEGMENTOS = [["", "Todas"], ["erro", "Erros"], ["funcao", "Funções novas"], ["atualizacao", "Atualizações"]] as const;
const SEM_FILTRO = { q: "", tipo: "", origem: "", prioridade: "", situacao: "abertas", ordem: "prioridade" };

// filtros e página ficam no endereço (#issues?tipo=erro), para recarregar e compartilhar o mesmo recorte
function doEndereco() {
  const p = new URLSearchParams(location.hash.split("?")[1] ?? "");
  const filtro = { ...SEM_FILTRO };
  for (const k of Object.keys(filtro) as (keyof typeof SEM_FILTRO)[]) filtro[k] = p.get(k) ?? filtro[k];
  return { filtro, pagina: Math.max(1, Number(p.get("pagina")) || 1) };
}

// pedido de cada texto ainda sem confirmação: fechar o modal e digitar o mesmo de novo não abre outra issue
const pendentes = new Map<string, string>();

const tempo = (horas?: number) => (horas == null ? "sem issues encerradas no período" : horas < 48 ? `tempo médio de ${num(horas)} h` : `tempo médio de ${dec(horas / 24)} dias`);

function Marcas({ i }: { i: IssueItem }) {
  return (
    <>
      <Chip tom={SITUACAO[i.situacao].tom}>{SITUACAO[i.situacao].rotulo}</Chip>
      <Chip>{TIPO[i.tipo]}</Chip>
      {i.prioridade ? <Chip tom={PRIORIDADE[i.prioridade].tom}>Prioridade {PRIORIDADE[i.prioridade].rotulo.toLowerCase()}</Chip> : null}
    </>
  );
}

export function IssuesTela() {
  const [filtro, setFiltro] = useState(() => doEndereco().filtro);
  const [pagina, setPagina] = useState(() => doEndereco().pagina);
  const [aberta, setAberta] = useState<IssueItem | null>(null);
  const [anexo, setAnexo] = useState<string | null>(null);
  const [nova, setNova] = useState(false);
  const [regra, setRegra] = useState<IssuesRegras | null>(null);
  const toast = useToast();
  const q = useDebounce(filtro.q, 300);
  const c = useCarga(() => {
    const p = new URLSearchParams({ pagina: String(pagina), por_pagina: "25" });
    for (const [k, v] of Object.entries({ ...filtro, q })) if (v) p.set(k, v);
    return get<IssuesPagina>("/plataforma/issues?" + p);
  }, [q, filtro.tipo, filtro.origem, filtro.prioridade, filtro.situacao, filtro.ordem, pagina]);
  useEffect(() => {
    const p = new URLSearchParams();
    for (const [k, v] of Object.entries(filtro)) if (v !== SEM_FILTRO[k as keyof typeof SEM_FILTRO]) p.set(k, v);
    if (pagina > 1) p.set("pagina", String(pagina));
    history.replaceState(null, "", p.size ? "#issues?" + p : "#issues");
  }, [filtro, pagina]);
  const mudar = (parte: Partial<typeof SEM_FILTRO>) => { setFiltro((f) => ({ ...f, ...parte })); setPagina(1); };
  const filtrando = JSON.stringify({ ...filtro, ordem: "" }) !== JSON.stringify({ ...SEM_FILTRO, ordem: "" });

  return (
    <section className="scr iss" aria-labelledby="h-iss">
      <div className="page-head">
        <div><h1 id="h-iss">Issues do GitHub</h1></div>
        <div className="actions"><button className="btn primary" onClick={() => setNova(true)} disabled={!c.dados?.configurado}>Abrir issue</button></div>
      </div>
      <Estado c={c} linhas={6}>{(l) => !l.configurado ? (
        <Card><Vazio titulo="Integração com o GitHub não configurada" texto="Falta a variável NITROUS_GITHUB_ISSUES_TOKEN no servidor, com acesso apenas às issues do repositório. Após a configuração, as issues aparecem nesta tela." /></Card>
      ) : !l.atualizado_em ? (
        <Card><Vazio titulo="Issues indisponíveis" texto="O GitHub não respondeu. Tente novamente em instantes."><button className="btn sm" onClick={c.recarregar}>Tentar novamente</button></Vazio></Card>
      ) : (
        <>
          {!l.disponivel ? <p className="note iss-nota" role="status"><Chip tom="warn">GitHub sem resposta</Chip> Lista lida {relativo(l.atualizado_em)}.</p> : null}
          {l.truncada ? <p className="note iss-nota" role="status">A leitura alcança apenas as issues e os pull requests mais recentes. Os totais e o gráfico não incluem registros mais antigos.</p> : null}
          <div className="grid kpis">
            <Kpi rotulo="Issues abertas" valor={num(l.resumo.abertas)} sub={`${num(l.resumo.abertas_prioridade_alta)} com prioridade alta`} />
            <Kpi rotulo="Abertas originadas no Sentry" valor={num(l.resumo.abertas_do_sentry)} sub="erros registrados pelo monitoramento" />
            <Kpi rotulo="Issues resolvidas em 7 dias" valor={num(l.resumo.fechadas_7_dias)} sub={tempo(l.resumo.horas_para_fechar)} />
            <Kpi rotulo="Issues reabertas" valor={num(l.resumo.reabertas)} sub="abertas novamente após o encerramento" />
          </div>
          <div className="card" style={{ marginBottom: 14 }}>
            <div className="toolbar">
              <div className="seg iss-seg" role="group" aria-label="Tipo de issue">
                {SEGMENTOS.map(([v, r]) => <button key={v} type="button" aria-pressed={filtro.tipo === v} onClick={() => mudar({ tipo: v })}>{r}</button>)}
              </div>
              <input className="in" type="search" name="q" autoComplete="off" placeholder="Título, texto ou número…" aria-label="Buscar issue" value={filtro.q} onChange={(e) => mudar({ q: e.target.value })} />
              <select className="sel" name="origem" aria-label="Origem" value={filtro.origem} onChange={(e) => mudar({ origem: e.target.value })}>
                <option value="">Todas as origens</option>
                {Object.entries(ORIGEM).map(([v, r]) => <option key={v} value={v}>{r}</option>)}
              </select>
              <select className="sel" name="prioridade" aria-label="Prioridade" value={filtro.prioridade} onChange={(e) => mudar({ prioridade: e.target.value })}>
                <option value="">Todas as prioridades</option>
                {Object.entries(PRIORIDADE).map(([v, p]) => <option key={v} value={v}>{p.rotulo}</option>)}
                <option value="sem">Sem prioridade</option>
              </select>
              <select className="sel" name="situacao" aria-label="Situação" value={filtro.situacao} onChange={(e) => mudar({ situacao: e.target.value })}>
                <option value="abertas">Issues abertas</option>
                {Object.entries(SITUACAO).map(([v, s]) => <option key={v} value={v}>{s.rotulo}</option>)}
                <option value="todas">Todas as situações</option>
              </select>
              <select className="sel" name="ordem" aria-label="Ordenação" value={filtro.ordem} onChange={(e) => mudar({ ordem: e.target.value })}>
                <option value="prioridade">Por prioridade</option>
                <option value="recentes">Mais recentes</option>
              </select>
              <span className="muted num" aria-live="polite">{num(l.total)} {l.total === 1 ? "issue" : "issues"}</span>
            </div>
            {l.itens.length === 0 ? (
              <div className="card-b"><Vazio titulo={filtrando ? "Nenhuma issue com esses filtros" : "Nenhuma issue aberta"} texto={filtrando ? "Altere os filtros ou limpe a busca." : "Erros, funções novas e atualizações registrados no GitHub aparecem nesta lista."}>
                {filtrando ? <button className="btn sm" onClick={() => mudar(SEM_FILTRO)}>Limpar filtros</button> : null}
              </Vazio></div>
            ) : (
              <>
                <div className="tw stack">
                  <table className="tbl-cards">
                    <thead><tr><th>Issue</th><th>Tipo</th><th>Origem</th><th>Prioridade</th><th>Situação</th><th>Entrega</th><th className="r">Ação</th></tr></thead>
                    <tbody>
                      {l.itens.map((i) => (
                        <tr key={i.numero} data-id={i.numero}>
                          <td className="iss-titulo"><b>{i.titulo}</b><span className="sub num">nº {i.numero}</span></td>
                          <td data-l="Tipo">{TIPO[i.tipo]}</td>
                          <td data-l="Origem">{ORIGEM[i.origem]}</td>
                          <td data-l="Prioridade">{i.prioridade ? <Chip tom={PRIORIDADE[i.prioridade].tom}>{PRIORIDADE[i.prioridade].rotulo}</Chip> : <span className="muted">Sem prioridade</span>}</td>
                          <td data-l="Situação"><Chip tom={SITUACAO[i.situacao].tom}>{SITUACAO[i.situacao].rotulo}</Chip></td>
                          <td data-l="Entrega">{i.lote ? `Lote ${i.lote}` : <span className="muted">{i.situacao === "fechada" ? "—" : "A definir"}</span>}</td>
                          <td className="r"><button className="btn sm" aria-label={`Abrir a issue nº ${i.numero}`} onClick={() => setAberta(i)}>Abrir</button></td>
                        </tr>
                      ))}
                    </tbody>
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
          <div className="grid">
            <Card classe="s7" titulo="Issues abertas e resolvidas por dia" sub="últimos 14 dias">
              <Grafico tipo="line" rotulos={l.serie.map((d) => diaCurto(d.dia))} series={[{ nome: "Abertas", cor: "--c2", v: l.serie.map((d) => d.abertas) }, { nome: "Resolvidas", cor: "--c4", v: l.serie.map((d) => d.fechadas) }]} />
              <details className="iss-numeros">
                <summary>Ver os números por dia</summary>
                <div className="tw">
                  <table>
                    <thead><tr><th>Dia</th><th className="r">Abertas</th><th className="r">Resolvidas</th></tr></thead>
                    <tbody>{l.serie.map((d) => <tr key={d.dia}><td className="num">{diaCurto(d.dia)}</td><td className="r num">{num(d.abertas)}</td><td className="r num">{num(d.fechadas)}</td></tr>)}</tbody>
                  </table>
                </div>
              </details>
            </Card>
            <Card classe="s5" titulo="Regras automáticas">
              <div className="row-sw">
                <div className="mid">Erro novo no Sentry abre issue<span>Até 5 por hora, apenas para erros surgidos após a ativação da regra. Sem nomes de empresas ou de pessoas.</span></div>
                <button type="button" className="sw" role="switch" aria-checked={l.regras.sentry_abre_issue} aria-label="Erro novo no Sentry abre issue" onClick={() => setRegra(l.regras)} />
              </div>
              {!l.regras.sentry_configurado ? <p className="hint">A leitura do Sentry não está configurada no servidor: a regra não abre issues até a configuração.</p> : null}
              <div className="row-sw">
                <div className="mid">Publicação encerra a issue<span>O GitHub encerra a issue quando a correção publicada a cita com «Fixes #número».</span></div>
              </div>
            </Card>
          </div>
        </>
      )}</Estado>
      <Ficha numero={aberta?.numero ?? null} nome="issue" chips={aberta ? <Marcas i={aberta} /> : undefined} fechar={() => setAberta(null)} verAnexo={setAnexo} />
      {anexo ? <VerImagem nome={anexo} fechar={() => setAnexo(null)} /> : null}
      {nova ? <NovaIssue fechar={() => setNova(false)} criada={(r) => { setNova(false); toast(`Issue nº ${r.numero} aberta`); c.recarregar(); }} /> : null}
      {regra ? (
        <ModalMotivo
          id="m-regra"
          titulo={regra.sentry_abre_issue ? "Desativar a abertura automática de issues" : "Ativar a abertura automática de issues"}
          texto={regra.sentry_abre_issue ? "Erros novos no Sentry deixam de abrir issues. As issues já abertas permanecem no GitHub." : "Cada erro novo no Sentry passa a abrir uma issue no GitHub, até 5 por hora."}
          botao={regra.sentry_abre_issue ? "Desativar a regra" : "Ativar a regra"}
          fechar={() => setRegra(null)}
          aoConfirmar={async (motivo) => {
            const r = await put<IssuesRegras>("/plataforma/issues/regras", { sentry_abre_issue: !regra.sentry_abre_issue, motivo });
            setRegra(null);
            toast(r.sentry_abre_issue ? "Regra ativada" : "Regra desativada");
            c.recarregar();
          }}
        />
      ) : null}
    </section>
  );
}

function NovaIssue({ fechar, criada }: { fechar: () => void; criada: (r: IssueCriada) => void }) {
  const [tipo, setTipo] = useState<IssueTipo>("erro");
  const [prioridade, setPrioridade] = useState<IssuePrioridade>("");
  const [titulo, setTitulo] = useState("");
  const [descricao, setDescricao] = useState("");
  const [erroTitulo, setErroTitulo] = useState("");
  const campoTitulo = useRef<HTMLInputElement>(null);
  const curto = titulo.trim().length < 3;
  const recusar = (mensagem: string) => { setErroTitulo(mensagem); campoTitulo.current?.focus(); };
  return (
    <ModalMotivo
      id="m-issue"
      titulo="Abrir issue"
      texto="A issue é criada no GitHub. E-mails, CPF/CNPJ, telefones, tokens e menções são removidos do texto antes do envio. Não informe nomes de clientes."
      botao="Abrir issue"
      fechar={fechar}
      valido={!curto}
      aoInvalidar={() => recusar("Informe um título com pelo menos 3 caracteres.")}
      campos={
        <>
          <label className="field" htmlFor="iss-titulo">Título</label>
          <input id="iss-titulo" ref={campoTitulo} className="in" data-foco maxLength={120} autoComplete="off" value={titulo} onChange={(e) => { setTitulo(e.target.value); setErroTitulo(""); }}
            aria-invalid={erroTitulo ? true : undefined} aria-describedby={erroTitulo ? "iss-titulo-erro" : undefined} />
          {erroTitulo ? <span id="iss-titulo-erro" className="hint" style={{ color: "var(--danger)" }}>{erroTitulo}</span> : null}
          <label className="field" htmlFor="iss-tipo">Tipo</label>
          <select id="iss-tipo" name="tipo" className="sel" value={tipo} onChange={(e) => setTipo(e.target.value as IssueTipo)}>
            <option value="erro">Erro</option>
            <option value="funcao">Função nova</option>
            <option value="atualizacao">Atualização</option>
          </select>
          <label className="field" htmlFor="iss-prioridade">Prioridade</label>
          <select id="iss-prioridade" name="prioridade" className="sel" value={prioridade} onChange={(e) => setPrioridade(e.target.value as IssuePrioridade)}>
            <option value="">Sem prioridade</option>
            {Object.entries(PRIORIDADE).map(([v, p]) => <option key={v} value={v}>{p.rotulo}</option>)}
          </select>
          <label className="field" htmlFor="iss-descricao">Descrição (opcional)</label>
          <textarea id="iss-descricao" className="ta" maxLength={4000} value={descricao} onChange={(e) => setDescricao(e.target.value)} />
        </>
      }
      aoConfirmar={async (motivo) => {
        const texto = { tipo, prioridade, titulo: titulo.trim(), descricao: descricao.trim() };
        const chave = JSON.stringify(texto);
        const pedido = pendentes.get(chave) ?? crypto.randomUUID();
        pendentes.set(chave, pedido);
        try {
          const r = await post<IssueCriada>("/plataforma/issues", { pedido, ...texto, motivo });
          pendentes.delete(chave);
          criada(r);
        } catch (e) {
          const doTitulo = e instanceof ApiError ? e.problem.errors?.find((x) => x.location?.endsWith("titulo")) : undefined;
          if (doTitulo?.message) recusar(doTitulo.message);
          throw e;
        }
      }}
    />
  );
}
