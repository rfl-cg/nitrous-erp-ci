import { useState, type ReactNode } from "react";
import { get, post } from "../api";
import { data, dataHora, num, relativo } from "../format";
import { Barra, Card, Chip, Estado, Grafico, Kpi, useCarga, useToast, Vazio, type Tom } from "../ui";
import { ModalMotivo } from "./motivo";
import type { Leitura, Painel, RepoTeste, Rodada } from "./github.tipos";
import "./github.css";

export function GitHubTela() {
  const c = useCarga(() => get<Painel>("/plataforma/github"), [], 60_000);
  return (
    <section className="scr gh" aria-labelledby="h-github">
      <div className="page-head">
        <div><h1 id="h-github">GitHub</h1><p className="muted">Código, testes e cópia de segurança do repositório.</p></div>
        {c.dados?.link ? <div className="actions"><Externo href={c.dados.link}>Abrir no GitHub</Externo></div> : null}
      </div>
      <Estado c={c} linhas={8}>{(p) => <Corpo p={p} recarregar={c.recarregar} />}</Estado>
    </section>
  );
}

const Externo = ({ href, children, rotulo }: { href: string; children: ReactNode; rotulo?: string }) => (
  <a className="btn sm" href={href} target="_blank" rel="noreferrer" aria-label={rotulo}>{children}</a>
);

const ESTADOS: Record<Rodada["estado"], [string, Tom]> = {
  na_fila: ["Na fila", ""], em_andamento: ["Em andamento", "info"], aprovada: ["Aprovada", "ok"], com_falha: ["Com falha", "bad"], cancelada: ["Cancelada", ""], outra: ["Sem conclusão", "warn"],
};

function duracao(s: number): string {
  if (s < 60) return `${s} s`;
  const min = Math.round(s / 60);
  return min < 60 ? `${min} min` : `${Math.floor(min / 60)} h ${String(min % 60).padStart(2, "0")} min`;
}

/** Os estados comuns de uma fonte: sem configuração, sem resposta e resposta antiga (mantida com a data). */
function Fonte({ f, nome, children }: { f: Leitura; nome: string; children: ReactNode }) {
  if (!f.configurado) return <Vazio titulo={`${nome}: não configurado`} texto={`Para consultar, informe no servidor: ${f.falta.join(", ")}.`} />;
  if (!f.disponivel && !f.atualizado_em) return <Vazio titulo={`${nome}: sem resposta do GitHub`} texto="Não foi possível ler agora. O console tenta novamente em cerca de 1 minuto." />;
  return (
    <>
      {!f.disponivel ? <p className="note gh-velha"><Chip tom="warn">Sem resposta do GitHub</Chip> Exibindo a leitura de {relativo(f.atualizado_em)}.</p> : null}
      {children}
    </>
  );
}

type Linha = Rodada & { repositorio: string };

function Corpo({ p, recarregar }: { p: Painel; recarregar: () => void }) {
  const [alvo, setAlvo] = useState<Linha | null>(null);
  const toast = useToast();
  const repos = p.repositorios_de_teste;
  const correndo = (r: Rodada) => r.estado === "em_andamento" || r.estado === "na_fila";
  // as em andamento primeiro; depois, da mais nova para a mais antiga
  const rodadas: Linha[] = repos.flatMap((r) => r.rodadas.map((x) => ({ ...x, repositorio: r.repositorio })))
    .sort((a, b) => Number(correndo(b)) - Number(correndo(a)) || b.iniciada_em.localeCompare(a.iniciada_em));
  return (
    <>
      <Indicadores p={p} />
      <div className="grid">
        <Card classe="s7" titulo="Testes no GitHub" plano>
          {!p.testes.configurado ? (
            <div className="gh-folga"><Fonte f={p.testes} nome="Testes">{null}</Fonte></div>
          ) : (
            <Rodadas rodadas={rodadas} repos={repos} repetir={setAlvo} />
          )}
        </Card>
        <Card classe="s5" titulo="Vagas de teste">
          {!p.testes.configurado ? <p className="note">As vagas aparecem depois de configurar os repositórios de teste.</p> : (
            <>
              {repos.map((r) => (
                <div key={r.repositorio} className="gh-vaga">
                  <Fonte f={r} nome={r.repositorio}><Barra rotulo={r.repositorio} v={r.vagas_em_uso} max={r.vagas} texto={`${num(r.vagas_em_uso)} de ${num(r.vagas)}`} /></Fonte>
                </div>
              ))}
              <p className="hint">Cada repositório de teste executa até {num(repos[0]?.vagas ?? 20)} trabalhos ao mesmo tempo. Os demais aguardam na fila.</p>
            </>
          )}
        </Card>
      </div>
      <div className="grid">
        <Card classe="s7" titulo="Alterações recentes na versão principal">
          <Fonte f={p.commits} nome="Alterações">
            {p.commits.itens.length === 0 ? <p className="note">Nenhuma alteração encontrada.</p> : (
              <ul className="gh-lista">{p.commits.itens.map((c, i) => <Item key={c.link ?? i} titulo={c.titulo} sub={dataHora(c.em)} link={c.link} />)}</ul>
            )}
          </Fonte>
        </Card>
        <Card classe="s5" titulo="Duração das rodadas completas" sub="minutos">
          {p.rodadas_completas.length === 0 ? (
            <p className="note">{!p.testes.configurado ? "O gráfico aparece depois de configurar os repositórios de teste."
              : !repos.some((r) => r.atualizado_em) ? "Sem resposta do GitHub. O console tenta novamente em cerca de 1 minuto." : "Nenhuma rodada completa encontrada."}</p>
          ) : (
            <Grafico tipo="bar" altura={180} unidade=" min" rotulos={[...p.rodadas_completas].reverse().map((r) => data(r.em).slice(0, 5))}
              series={[{ nome: "Duração", cor: "--c1", v: [...p.rodadas_completas].reverse().map((r) => Math.round(r.duracao_segundos / 60)) }]} />
          )}
        </Card>
      </div>
      <div className="grid">
        <Card classe="s6" titulo="Pull requests abertos">
          <Fonte f={p.pull_requests} nome="Pull requests">
            {p.pull_requests.itens.length === 0 ? <p className="note">Nenhum pull request aberto.</p> : (
              <ul className="gh-lista">{p.pull_requests.itens.map((r) => (
                <Item key={r.numero} titulo={r.titulo} sub={`Nº ${r.numero} · ${r.ramo} · atualizado ${relativo(r.atualizado_em)}${r.rascunho ? " · rascunho" : ""}`} link={r.link} />
              ))}</ul>
            )}
            {p.pull_requests.mais ? <p className="hint">Há mais pull requests no GitHub.</p> : null}
          </Fonte>
        </Card>
        <Card classe="s6" titulo="Ramos além do principal">
          <Fonte f={p.ramos} nome="Ramos">
            {p.ramos.itens.length === 0 ? <p className="note">Nenhum ramo além do principal.</p> : (
              <ul className="gh-lista">{p.ramos.itens.map((r) => <Item key={r.nome} titulo={r.nome} link={r.link} />)}</ul>
            )}
            {p.ramos.mais ? <p className="hint">Há mais ramos no GitHub.</p> : null}
          </Fonte>
        </Card>
      </div>
      {alvo ? (
        <ModalMotivo id="m-repetir" titulo="Repetir partes com falha" botao="Repetir falha" fechar={() => setAlvo(null)}
          texto={<>O GitHub executa novamente somente as partes com falha da rodada «{alvo.nome}», em {alvo.repositorio}.</>}
          aoConfirmar={async (motivo) => {
            const [dono, repo] = alvo.repositorio.split("/").map(encodeURIComponent);
            await post(`/plataforma/github/rodadas/${dono}/${repo}/${alvo.id}/repetir`, { motivo });
            toast("Repetição solicitada ao GitHub.");
            setAlvo(null);
            recarregar();
          }} />
      ) : null}
    </>
  );
}

function Item({ titulo, sub, link }: { titulo: string; sub?: string; link?: string }) {
  const corpo = <><span className="gh-titulo">{titulo}</span>{sub ? <small>{sub}</small> : null}</>;
  return <li>{link ? <a href={link} target="_blank" rel="noreferrer">{corpo}</a> : <span>{corpo}</span>}</li>;
}

function Indicadores({ p }: { p: Painel }) {
  const repos = p.repositorios_de_teste;
  const lidos = repos.filter((r) => r.atualizado_em);
  const emAndamento = lidos.reduce((a, r) => a + r.rodadas_em_andamento, 0);
  const emUso = lidos.reduce((a, r) => a + r.vagas_em_uso, 0);
  const vagas = lidos.reduce((a, r) => a + r.vagas, 0);
  const ultima = p.rodadas_completas[0];
  const copia = p.copia;
  const semTestes = !p.testes.configurado ? "Testes não configurados" : "Sem resposta do GitHub";
  return (
    <div className="grid kpis">
      <Kpi rotulo="Testes em andamento" valor={lidos.length ? num(emAndamento) : "—"} unidade={lidos.length ? (emAndamento === 1 ? "rodada" : "rodadas") : undefined}
        sub={lidos.length ? `${num(emUso)} de ${num(vagas)} vagas em uso${lidos.length < repos.length || lidos.some((r) => r.vagas_parcial) ? " (parcial)" : ""}` : semTestes} />
      <Kpi rotulo="Última rodada completa"
        valor={!ultima ? "—" : ultima.partes_total ? `${ultima.partes_aprovadas}/${ultima.partes_total}` : ultima.aprovada ? "Aprovada" : "Com falha"}
        unidade={ultima?.partes_total ? "partes aprovadas" : undefined}
        sub={ultima ? <><span className={`delta ${ultima.aprovada ? "up" : "down"}`}>{ultima.aprovada ? "Aprovada" : "Com falha"}</span> · {relativo(ultima.em)}</> : lidos.length ? "Nenhuma encontrada" : semTestes} />
      <Kpi rotulo="Issues abertas" valor={p.issues.total ?? "—"}
        sub={!p.issues.configurado ? "GitHub não configurado" : p.issues.total === undefined ? "Contagem indisponível" : !p.issues.disponivel ? `Leitura de ${relativo(p.issues.atualizado_em)}` : p.issues.link ? <a href={p.issues.link} target="_blank" rel="noreferrer">Ver no GitHub</a> : undefined} />
      <Kpi rotulo="Cópia de segurança do GitHub"
        valor={!copia.configurado ? "—" : !copia.disponivel ? "Indisponível" : !copia.em ? "Nenhuma" : copia.atrasada ? "Atrasada" : "Em dia"}
        sub={!copia.configurado ? `Falta ${copia.falta.join(", ")}` : !copia.disponivel ? "A pasta das cópias não pôde ser lida" : copia.em ? `Última: ${dataHora(copia.em)}` : "A pasta das cópias está vazia"} />
    </div>
  );
}

const MAXIMO = 15;

function Rodadas({ rodadas, repos, repetir }: { rodadas: Linha[]; repos: RepoTeste[]; repetir: (r: Linha) => void }) {
  const [todas, setTodas] = useState(false);
  const semResposta = repos.filter((r) => !r.disponivel);
  const visiveis = todas ? rodadas : rodadas.slice(0, MAXIMO);
  return (
    <>
      {semResposta.map((r) => (
        <p key={r.repositorio} className="note gh-velha gh-folga">
          <Chip tom="warn">Sem resposta do GitHub</Chip> {r.repositorio}: {r.atualizado_em ? `exibindo a leitura de ${relativo(r.atualizado_em)}.` : "ainda sem leitura."}
        </p>
      ))}
      {rodadas.length === 0 ? <div className="gh-folga"><Vazio titulo="Nenhuma rodada de teste" texto={semResposta.length ? "A lista aparece quando o GitHub responder." : "Os repositórios de teste ainda não têm rodadas."} /></div> : (
        <div className="tw"><table className="tbl-cards">
          <thead><tr><th>Rodada</th><th>Situação</th><th className="r">Partes aprovadas</th><th className="r">Duração</th><th><span className="sr">Ações</span></th></tr></thead>
          <tbody>{visiveis.map((r) => (
            <tr key={`${r.repositorio}-${r.id}`}>
              <td>
                <b>{r.nome}</b>
                <span className="sub">{r.repositorio} · {r.fluxo} · {r.ramo}</span>
                {r.falhas.length ? <span className="sub gh-falhas">Com falha: {r.falhas.join(", ")}</span> : null}
              </td>
              <td data-l="Situação"><Chip tom={ESTADOS[r.estado][1]}>{ESTADOS[r.estado][0]}</Chip></td>
              <td data-l="Partes aprovadas" className="r num">{r.partes_total ? `${r.partes_aprovadas} de ${r.partes_total}` : "—"}</td>
              <td data-l="Duração" className="r num">{duracao(r.duracao_segundos)}</td>
              <td className="gh-acoes">
                {r.pode_repetir ? <button className="btn sm" aria-label={`Repetir falha da rodada ${r.nome}`} onClick={() => repetir(r)}>Repetir falha</button> : null}
                {r.link ? <Externo href={r.link} rotulo={`Abrir a rodada ${r.nome} no GitHub`}>Abrir</Externo> : null}
              </td>
            </tr>
          ))}</tbody>
        </table></div>
      )}
      {rodadas.length > MAXIMO ? (
        <div className="gh-folga"><button className="btn sm" aria-expanded={todas} onClick={() => setTodas(!todas)}>{todas ? "Mostrar menos" : `Mostrar as ${rodadas.length} rodadas`}</button></div>
      ) : null}
    </>
  );
}
