import { copiarTexto } from "../../../web/src/lib/copiar.ts";
import { get, ApiError } from "../api";
import { Camada, Chip, ErroCaixa, Esqueleto, Icone, useCarga, useToast } from "../ui";
import { deslocamento, falhas, GRAVIDADE, quando, RESULTADO, TIPO } from "./logs-filtro";
import type { CaminhoOperacao, Registro } from "./logs.tipos";

const CANAL: Record<string, string> = { web: "Computador ou celular (navegador)", api: "API", mcp: "Agente (MCP)", console: "Console", assistente: "Assistente", tarefa: "Tarefa automática" };

/** Gaveta de um registro: o caminho da operação e o que foi gravado (só códigos, identificadores e datas). */
export function DetalheRegistro({ registro, fechar }: { registro: Registro | null; fechar: () => void }) {
  return (
    <Camada aberta={!!registro} fechar={fechar} tipo="drawer" rotuloId="logs-det-t">
      {registro ? <Conteudo r={registro} fechar={fechar} /> : null}
    </Camada>
  );
}

function Conteudo({ r, fechar }: { r: Registro; fechar: () => void }) {
  const dados: [string, React.ReactNode][] = [
    ["Data e hora", quando(r.quando)],
    ["Empresa", r.empresa_nome || "Nenhuma"],
    ["Usuário ou agente", r.usuario || r.agente || "Não informado"],
    ["Área", r.area_nome],
    ["Tipo", TIPO[r.tipo]],
    ["Resultado", RESULTADO[r.resultado]],
    ...(r.canal && CANAL[r.canal] ? ([["Canal", CANAL[r.canal]]] as [string, string][]) : []),
    ["Código da ação", <code className="mono">{r.acao}</code>],
    ...(r.codigo_erro ? ([["Código do erro", <code className="mono">{r.codigo_erro}</code>]] as [string, React.ReactNode][]) : []),
    ...(r.objeto ? ([["Identificador do objeto", <code className="mono">{r.objeto}</code>]] as [string, React.ReactNode][]) : []),
    ...(r.loja ? ([["Identificador da loja", <code className="mono">{r.loja}</code>]] as [string, React.ReactNode][]) : []),
  ];
  return (
    <>
      <div className="dr-h">
        <div className="grow logs-quebra">
          <h2 id="logs-det-t">{r.rotulo}</h2>
          <Chip tom={GRAVIDADE[r.gravidade].tom}>{GRAVIDADE[r.gravidade].rotulo}</Chip>
        </div>
        <button className="icon-btn" onClick={fechar} aria-label="Fechar o registro" data-foco><Icone nome="x" /></button>
      </div>
      <div className="dr-b">
        {r.operacao ? <Operacao codigo={r.operacao} registro={r.id} empresa={r.empresa} /> : <p className="note">Este registro não tem código de operação: não há caminho para exibir.</p>}
        <section>
          <h3>Dados do registro</h3>
          <dl className="logs-dl">
            {dados.map(([t, v]) => (
              <div key={t}><dt>{t}</dt><dd>{v}</dd></div>
            ))}
          </dl>
        </section>
      </div>
    </>
  );
}

// «empresa» separa operações de empresas diferentes que usaram o mesmo código
function Operacao({ codigo, registro, empresa }: { codigo: string; registro: string; empresa?: string }) {
  const toast = useToast();
  const c = useCarga(() => get<CaminhoOperacao>(`/plataforma/registros/operacao/${encodeURIComponent(codigo)}${empresa ? `?empresa=${encodeURIComponent(empresa)}` : ""}`), [codigo, empresa]);
  const copiar = async () => toast((await copiarTexto(codigo)) ? "Código da operação copiado" : "Não foi possível copiar. Selecione o código manualmente.");
  const semPassos = c.erro instanceof ApiError && c.erro.status === 404;
  return (
    <>
      <section>
        <h3>Código da operação</h3>
        <div className="logs-codigo">
          <code className="mono">{codigo}</code>
          <button className="btn sm" onClick={copiar}>Copiar código</button>
        </div>
      </section>
      <section aria-busy={c.carregando}>
        <h3>Caminho da operação</h3>
        {semPassos ? (
          <p className="note">Nenhum passo encontrado para este código.</p>
        ) : c.erro && !c.dados ? (
          <ErroCaixa erro={c.erro} tentar={c.recarregar} />
        ) : !c.dados ? (
          <Esqueleto linhas={4} />
        ) : (
          <>
            {falhas(c.dados.fontes).map((f) => (
              <p key={f.nome} className="note" role="status"><Chip tom="warn">Caminho incompleto</Chip> {f.nome}: {f.motivo}</p>
            ))}
            <ol className="logs-caminho">
              {c.dados.passos.map((p) => (
                <li key={`${p.fonte}-${p.id}-${p.acao}`} className={p.gravidade} aria-current={p.id === registro ? "step" : undefined}>
                  <b>{p.rotulo}</b>
                  <span>{p.area_nome} · {p.usuario || p.agente || "Sistema"}{p.gravidade !== "info" ? ` · ${GRAVIDADE[p.gravidade].rotulo}` : ""}</span>
                  <time dateTime={p.quando}>{deslocamento(p.deslocamento_ms)}</time>
                </li>
              ))}
            </ol>
            {c.dados.cortado ? <p className="note">Exibidos os primeiros 200 passos da operação.</p> : null}
          </>
        )}
      </section>
    </>
  );
}
