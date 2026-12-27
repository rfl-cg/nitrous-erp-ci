import { get } from "../api";
import { bytes, dataHora, dec, diaCurto, num, relativo } from "../format";
import type { Banco } from "../tipos";
import { Barra, Card, Chip, Estado, Grafico, Kpi, useCarga } from "../ui";

export function BancoTela() {
  const c = useCarga(() => get<Banco>("/plataforma/banco"), [], 120_000);
  return (
    <section className="scr" aria-labelledby="h-db">
      <div className="page-head"><div><div className="eyebrow">CD-04 · PostgreSQL {c.dados?.versao_postgres ?? ""} · leitura agregada pelo papel nitrous_sys</div><h1 id="h-db">Banco e backups</h1></div></div>
      <Estado c={c} linhas={6}>{(b) => <Corpo b={b} />}</Estado>
    </section>
  );
}

function ms(n: number) {
  return n >= 1000 ? dec(n / 1000) + " s" : Math.round(n) + " ms";
}

function Corpo({ b }: { b: Banco }) {
  const bk = b.backup;
  const conexPct = b.conexoes.maximo ? (b.conexoes.total / b.conexoes.maximo) * 100 : 0;
  const maxEmp = Math.max(...b.por_empresa.map((e) => e.bytes), 1);
  const recentes = [...bk.recentes].reverse();
  return (
    <>
      <div className="grid kpis">
        <Kpi rotulo="Tamanho do banco" valor={bytes(b.tamanho_bytes)} sub={`${b.maiores_tabelas.length ? "maior tabela: " + b.maiores_tabelas[0].tabela : ""}`} />
        <Kpi rotulo="Conexões" valor={num(b.conexoes.total)} unidade={`/ ${num(b.conexoes.maximo)}`} meter={{ v: conexPct }} sub={`${b.conexoes.ativas} ativas agora`} />
        <Kpi rotulo="Último backup" valor={bk.ultimo ? relativo(bk.ultimo.em) : "—"} sub={bk.ultimo ? <><Chip tom={(bk.idade_horas ?? 0) > 36 ? "bad" : "ok"}>{(bk.idade_horas ?? 0) > 36 ? "Atrasado" : "Concluído"}</Chip> {bytes(bk.ultimo.bytes)}</> : bk.configurado ? "nenhum arquivo encontrado" : "pasta de backups não montada"} />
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
        <Card classe="s5" titulo="Cópia fora da VPS (Cloudflare R2)" acao={<Chip tom={bk.copia_externa.configurada ? "ok" : "warn"} apagado={!bk.copia_externa.configurada}>{bk.copia_externa.configurada ? "Configurado" : "Não configurado"}</Chip>}>
          {bk.copia_externa.configurada ? (
            <dl className="kv"><dt>Último envio</dt><dd>{dataHora(bk.copia_externa.ultimo_ok)}</dd></dl>
          ) : (
            <div className="empty"><b>Backups armazenados apenas na própria VPS</b><p>A perda da VPS implica a perda dos backups. Configure o bucket R2 para o envio diário de uma cópia criptografada.</p>
              <div><button className="btn primary sm" aria-disabled="true" title="Depende da conta R2 (PENDENCIAS)">Configurar R2</button></div></div>
          )}
        </Card>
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
      <Card titulo="Maiores tabelas" plano>
        <div className="tw"><table>
          <thead><tr><th>Tabela</th><th className="r">Tamanho</th><th className="r">Linhas (estimadas)</th></tr></thead>
          <tbody>{b.maiores_tabelas.map((t) => <tr key={t.tabela}><td className="mono">{t.tabela}</td><td className="r num">{bytes(t.bytes)}</td><td className="r num">{num(t.linhas_estimadas)}</td></tr>)}</tbody>
        </table></div>
      </Card>
    </>
  );
}
