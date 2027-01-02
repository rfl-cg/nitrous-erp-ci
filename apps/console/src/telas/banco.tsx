import { useEffect, useState } from "react";
import { get, post } from "../api";
import { bytes, data, dataHora, dec, diaCurto, num, relativo } from "../format";
import type { Banco, RotinaDeBackup } from "../tipos";
import { Barra, Card, Chip, Estado, Grafico, Kpi, useCarga, useToast, type Tom } from "../ui";
import { ModalMotivo } from "./motivo";
import { useAcesso } from "../acesso";

export function BancoTela() {
  // consulta frequente só enquanto há um pedido aguardando ou em execução: a tela mede o banco inteiro a cada vez
  const [intervalo, setIntervalo] = useState(120_000);
  const c = useCarga(() => get<Banco>("/plataforma/banco"), [], intervalo);
  const pedidoAberto = !!c.dados?.rotina.pedidos.some((p) => p.situacao !== "nenhum");
  useEffect(() => setIntervalo(pedidoAberto ? 15_000 : 120_000), [pedidoAberto]);
  return (
    <section className="scr" aria-labelledby="h-db">
      <div className="page-head"><div><div className="eyebrow">PostgreSQL {c.dados?.versao_postgres ?? ""}</div><h1 id="h-db">Banco e backups</h1></div></div>
      <Estado c={c} linhas={6}>{(b) => <Corpo b={b} recarregar={c.recarregar} />}</Estado>
    </section>
  );
}

function ms(n: number) {
  return n >= 1000 ? dec(n / 1000) + " s" : Math.round(n) + " ms";
}

const PEDIDOS = {
  backup: { nome: "Backup sob demanda", botao: "Fazer backup agora", titulo: "Fazer backup agora", texto: "O servidor executa um backup do banco e dos arquivos em até um minuto. Ficam armazenadas as 2 cópias sob demanda mais recentes, separadas das cópias diárias. O intervalo mínimo entre backups sob demanda é de 30 minutos." },
  restauracao: { nome: "Teste de restauração sob demanda", botao: "Testar restauração", titulo: "Testar restauração", texto: "O servidor restaura a cópia mais recente armazenada fora do servidor, e não o backup local, em um banco descartável. A operação consome disco e memória por alguns minutos." },
} as const;
type Tipo = keyof typeof PEDIDOS;

const minutos = (s: number) => (s < 60 ? `${s} s` : `${Math.round(s / 60)} min`);

const ORIGENS = { agendada: "cópia agendada", deploy: "cópia anterior a uma atualização", sob_demanda: "cópia sob demanda" } as const;

// O atraso é o da agenda: uma cópia de outra origem aparece como último backup, mas não a põe em dia.
// `cartao` é o selo de «Último backup», que precisa dizer que é a agenda; `linha`, o de «No servidor».
function seloDaAgenda(bk: Banco["backup"]): { tom: Tom; cartao: string; linha: string } {
  if (bk.atrasado) return { tom: "bad", cartao: "Agenda atrasada", linha: "Atrasada" };
  return bk.ultimo_agendado ? { tom: "ok", cartao: "Concluído", linha: "Em dia" } : { tom: "warn", cartao: "Agenda pendente", linha: "Agenda pendente" };
}

function textoDoServidor(bk: Banco["backup"] & { ultimo: NonNullable<Banco["backup"]["ultimo"]> }) {
  const u = bk.ultimo;
  const texto = `Último backup em ${dataHora(u.em)} (${bytes(u.bytes)}), ${ORIGENS[u.origem]}.`;
  if (u.origem === "agendada") return texto;
  return `${texto} ${bk.ultimo_agendado ? `Último backup agendado em ${dataHora(bk.ultimo_agendado.em)}.` : "Nenhum backup agendado até o momento."}`;
}

function situacaoDoPedido(p: RotinaDeBackup["pedidos"][number]) {
  if (p.situacao === "aguardando") return `Aguardando o servidor desde ${dataHora(p.pedido_em)}`;
  if (p.situacao === "em_execucao") return `Em execução desde ${dataHora(p.pedido_em)}`;
  if (p.ultimo_em) return `Última execução ${p.ultimo_ok ? "concluída" : "com falha"} em ${dataHora(p.ultimo_em)} (${minutos(p.ultima_duracao_segundos ?? 0)})`;
  return "Nenhuma execução pedida por esta tela";
}

function Copias({ b, recarregar }: { b: Banco; recarregar: () => void }) {
  const { dono } = useAcesso();
  const [pedindo, setPedindo] = useState<Tipo | null>(null);
  const toast = useToast();
  const bk = b.backup;
  const gh = b.copia_github;
  const externaAtrasada = bk.copia_externa.atrasada;
  const copias: { nome: string; tom: Tom; selo: string; texto: string }[] = [
    !bk.configurado ? { nome: "No servidor", tom: "", selo: "Não configurada", texto: "A pasta de backups não está montada no contêiner da API (NITROUS_CONSOLE_BACKUP_DIR)." }
      : !bk.ultimo ? { nome: "No servidor", tom: "bad", selo: "Sem arquivo", texto: "Nenhum backup encontrado na pasta." }
        : { nome: "No servidor", tom: seloDaAgenda(bk).tom, selo: seloDaAgenda(bk).linha, texto: textoDoServidor({ ...bk, ultimo: bk.ultimo }) },
    !bk.copia_externa.configurada ? { nome: "Fora do servidor", tom: "warn", selo: "Não configurada", texto: "Backups armazenados apenas no próprio servidor: a perda do servidor implica a perda dos backups." }
      : { nome: "Fora do servidor", tom: externaAtrasada ? "bad" : "ok", selo: externaAtrasada ? "Atrasada" : "Em dia", texto: bk.copia_externa.ultimo_ok ? `Último envio confirmado em ${dataHora(bk.copia_externa.ultimo_ok)}.` : "Nenhum envio confirmado." },
    !gh.configurado ? { nome: "Código no GitHub", tom: "", selo: "Não configurada", texto: "A pasta da cópia do GitHub não está montada (NITROUS_CONSOLE_BACKUP_GITHUB_DIR)." }
      : !gh.disponivel ? { nome: "Código no GitHub", tom: "bad", selo: "Ilegível", texto: "A pasta da cópia do GitHub não pôde ser lida." }
        : !gh.em ? { nome: "Código no GitHub", tom: "bad", selo: "Sem arquivo", texto: "Nenhuma cópia encontrada na pasta." }
          : { nome: "Código no GitHub", tom: gh.atrasada ? "bad" : "ok", selo: gh.atrasada ? "Atrasada" : "Em dia", texto: `Cópia de ${dataHora(gh.em)}: ${gh.arquivo}` },
  ];
  return (
    <Card classe="s5" titulo="Cópias de segurança" plano>
      <ul className="list" aria-label="Cópias de segurança">
        {copias.map((c) => (
          <li className="li" key={c.nome}>
            <div className="mid" style={{ overflowWrap: "anywhere" }}><b>{c.nome}</b><span>{c.texto}</span></div>
            <Chip tom={c.tom}>{c.selo}</Chip>
          </li>
        ))}
        {b.rotina.pedidos.map((p) => (
          <li className="li" key={p.tipo} style={{ flexWrap: "wrap" }}>
            <div className="mid"><b>{PEDIDOS[p.tipo].nome}</b><span>{situacaoDoPedido(p)}</span></div>
            {dono ? <button className="btn sm" disabled={!b.rotina.instalada || p.situacao !== "nenhum"} aria-describedby={b.rotina.instalada ? undefined : "rotina-ausente"} onClick={() => setPedindo(p.tipo)}>{PEDIDOS[p.tipo].botao}</button> : null}
          </li>
        ))}
      </ul>
      {b.rotina.instalada ? null : (
        <p className="note" id="rotina-ausente" style={{ padding: "0 16px 14px" }}>
          A rotina que executa backups sob demanda não está instalada neste servidor{b.rotina.sinal_em ? ` (último sinal em ${dataHora(b.rotina.sinal_em)})` : ""}. Os backups agendados não dependem dela.
        </p>
      )}
      {pedindo ? (
        <ModalMotivo id="m-rotina" titulo={PEDIDOS[pedindo].titulo} texto={PEDIDOS[pedindo].texto} botao="Registrar pedido" fechar={() => setPedindo(null)}
          aoConfirmar={async (motivo) => { await post("/plataforma/banco/pedidos", { tipo: pedindo, motivo }); setPedindo(null); toast("Pedido registrado"); recarregar(); }} />
      ) : null}
    </Card>
  );
}

function Diagnostico({ b }: { b: Banco }) {
  return (
    <>
      <div className="grid">
        <Card classe="s6" titulo="Crescimento por empresa" sub="últimos 30 dias, as 8 que mais cresceram" plano>
          {b.crescimento.length === 0 ? <p className="note" style={{ padding: "0 16px 14px" }}>Sem dados.</p> : (
            <ul className="list" aria-label="Crescimento por empresa">
              {b.crescimento.map((e) => (
                <li className="li" key={e.id}>
                  <div className="mid" style={{ overflowWrap: "anywhere" }}><b>{e.nome}</b><span>{e.desde ? `Desde ${data(e.desde + "T12:00:00Z")}` : "Sem medição anterior"}</span></div>
                  <div style={{ textAlign: "right", flex: "none" }}>
                    <b className="num">{e.variacao_bytes === undefined ? "—" : (e.variacao_bytes > 0 ? "+" : e.variacao_bytes < 0 ? "−" : "") + bytes(Math.abs(e.variacao_bytes))}</b>
                    <div className="note num">Total {bytes(e.bytes)}</div>
                  </div>
                </li>
              ))}
            </ul>
          )}
        </Card>
        <Card classe="s6" titulo="Consultas bloqueadas" sub="aguardando outra operação liberar o registro" plano>
          {b.consultas_bloqueadas.length === 0 ? <p className="note" style={{ padding: "0 16px 14px" }}>Nenhuma consulta bloqueada no momento.</p> : (
            <ul className="list" aria-label="Consultas bloqueadas">
              {b.consultas_bloqueadas.map((q) => (
                <li className="li" key={q.processo}>
                  <div className="mid"><b>{q.operacao || "Comando não identificado"} · processo {q.processo}</b><span>Bloqueada por {q.bloqueada_por} {q.bloqueada_por === 1 ? "conexão" : "conexões"}</span></div>
                  <Chip tom={q.segundos >= 60 ? "bad" : "warn"}>{minutos(q.segundos)}</Chip>
                </li>
              ))}
            </ul>
          )}
        </Card>
      </div>
      <div className="grid"><Card classe="s12" titulo="Índices sem uso" sub={b.estatisticas_desde ? `nenhuma leitura desde ${dataHora(b.estatisticas_desde)}` : "nenhuma leitura registrada pelo banco"} plano>
        {b.indices_sem_uso.length === 0 ? <p className="note" style={{ padding: "0 16px 14px" }}>Nenhum índice sem uso.</p> : (
          <>
            <ul className="list" aria-label="Índices sem uso">
              {b.indices_sem_uso.map((i) => (
                <li className="li" key={i.indice}>
                  <div className="mid" style={{ overflowWrap: "anywhere" }}><b className="mono">{i.indice}</b><span>Tabela {i.tabela}</span></div>
                  <span className="num" style={{ flex: "none" }}>{bytes(i.bytes)}</span>
                </li>
              ))}
            </ul>
            <p className="note" style={{ padding: "0 16px 14px" }}>Lista apenas para análise: excluir um índice exige uma alteração no sistema.</p>
          </>
        )}
      </Card></div>
    </>
  );
}

function Corpo({ b, recarregar }: { b: Banco; recarregar: () => void }) {
  const bk = b.backup;
  const conexPct = b.conexoes.maximo ? (b.conexoes.total / b.conexoes.maximo) * 100 : 0;
  const maxEmp = Math.max(...b.por_empresa.map((e) => e.bytes), 1);
  const recentes = [...bk.recentes].reverse();
  return (
    <>
      <div className="grid kpis">
        <Kpi rotulo="Tamanho do banco" valor={bytes(b.tamanho_bytes)} sub={`${b.maiores_tabelas.length ? "maior tabela: " + b.maiores_tabelas[0].tabela : ""}`} />
        <Kpi rotulo="Conexões" valor={num(b.conexoes.total)} unidade={`/ ${num(b.conexoes.maximo)}`} meter={{ v: conexPct }} sub={`${b.conexoes.ativas} ativas agora`} />
        <Kpi rotulo="Último backup" valor={bk.ultimo ? relativo(bk.ultimo.em) : "—"} sub={bk.ultimo ? <><Chip tom={seloDaAgenda(bk).tom}>{seloDaAgenda(bk).cartao}</Chip> {bytes(bk.ultimo.bytes)}</> : bk.configurado ? "nenhum arquivo encontrado" : "pasta de backups não montada"} />
        <Kpi rotulo="Teste de restauração" valor={bk.teste_restauracao ? dataHora(bk.teste_restauracao.em).slice(0, 10) : "—"} sub={bk.teste_restauracao ? <><Chip tom={bk.teste_restauracao.ok ? "ok" : "bad"}>{bk.teste_restauracao.ok ? "Restaurou" : "Falhou"}</Chip> em {Math.round(bk.teste_restauracao.duracao_segundos / 60)} min</> : "sem registro do teste"} />
      </div>
      <div className="grid">
        <Card classe="s6" titulo="Espaço por empresa" sub="8 maiores (estimativa)">
          {b.por_empresa.length === 0 ? <p className="note">Sem dados.</p> : b.por_empresa.map((e) => <Barra key={e.id} rotulo={e.nome} v={e.bytes} max={maxEmp} texto={bytes(e.bytes)} />)}
          <p className="hint">Cada tabela é repartida pela fração de linhas da empresa. A finalidade é comparativa, não de cobrança.</p>
        </Card>
        <Card classe="s6" titulo="Backups" sub="tamanho dos mais recentes (GB)">
          {recentes.length < 2 ? <p className="note">{bk.configurado ? "Backups insuficientes para o gráfico." : "A pasta de backups não está montada no contêiner da API (NITROUS_CONSOLE_BACKUP_DIR)."}</p> : (
            <Grafico tipo="bar" altura={170} unidade=" GB" rotulos={recentes.map((r) => diaCurto(r.em))} series={[{ nome: "Backup", cor: "--c4", v: recentes.map((r) => Number((r.bytes / 1024 ** 3).toFixed(3))) }]} />
          )}
        </Card>
      </div>
      <div className="grid">
        <Copias b={b} recarregar={recarregar} />
        <Card classe="s7" titulo="Consultas mais lentas" sub={b.pg_stat_statements ? "pg_stat_statements" : undefined} plano>
          {!b.pg_stat_statements ? (
            <div style={{ padding: "0 16px 16px" }}><div className="empty"><b>pg_stat_statements não está instalado</b><p>Ative a extensão no Postgres (shared_preload_libraries e CREATE EXTENSION) para ver as consultas mais lentas aqui.</p></div></div>
          ) : (
            <div className="tw"><table>
              <thead><tr><th>Consulta</th><th className="r">Chamadas</th><th className="r">Média</th><th className="r">Total</th></tr></thead>
              <tbody>{b.consultas_lentas.map((q, i) => <tr key={i}><td className="mono">{q.consulta}</td><td className="r num">{num(q.chamadas)}</td><td className="r num">{ms(q.media_ms)}</td><td className="r num">{ms(q.total_ms)}</td></tr>)}</tbody>
            </table></div>
          )}
        </Card>
      </div>
      <Diagnostico b={b} />
      <Card titulo="Maiores tabelas" plano>
        <div className="tw"><table>
          <thead><tr><th>Tabela</th><th className="r">Tamanho</th><th className="r">Linhas (estimadas)</th></tr></thead>
          <tbody>{b.maiores_tabelas.map((t) => <tr key={t.tabela}><td className="mono">{t.tabela}</td><td className="r num">{bytes(t.bytes)}</td><td className="r num">{num(t.linhas_estimadas)}</td></tr>)}</tbody>
        </table></div>
      </Card>
    </>
  );
}
