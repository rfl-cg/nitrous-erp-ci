import { useState } from "react";
import { ApiError, get, post } from "../api";
import { data, num } from "../format";
import { Card, Chip, Estado, useCarga, useToast } from "../ui";
import { ModalMotivo } from "./motivo";
import { Campo, ModalForm, Texto } from "./planos-form";
import type { Servicos } from "./planos.tipos";
import type { Liberacoes, Observacoes, PreviaBloqueio } from "./servicos-bloqueio.tipos";
import "./servicos-bloqueio.css";

const ISENCAO: Record<PreviaBloqueio["isentas"][number]["motivo"], string> = {
  teste: "Em período de teste",
  situacao: "Empresa suspensa ou cancelada",
  sem_limites: "Conta sem limites",
  liberacao_manual: "Todos os serviços liberados manualmente",
};
const CANAL = { http: "Sistema", mcp: "Agente (MCP)", job: "Tarefa automática" };
const ORIGEM = { adicional: "Adicional contratado", manual: "Liberação manual", cupom: "Cupom" };
/** Dia sem hora é lido ao meio-dia de Brasília, para não voltar um dia no fuso. */
const dia = (iso: string) => data(iso.length === 10 ? `${iso}T12:00:00-03:00` : iso);
const quantas = (n: number) => `${num(n)} ${n === 1 ? "empresa" : "empresas"}`;

type Janela =
  | { tipo: "ativar" | "desativar" }
  | { tipo: "conceder"; empresa: PreviaBloqueio["afetadas"][number] }
  | { tipo: "retirar"; liberacao: Liberacoes["itens"][number] };

/** SAAS-03: ativa e desativa o bloqueio de serviços fora do plano, com a lista de quem ele alcança. */
export function ServicosBloqueioCard() {
  const previa = useCarga(() => get<PreviaBloqueio>("/plataforma/liberacoes/bloqueio"), []);
  const servicos = useCarga(() => get<Servicos>("/plataforma/servicos"), []);
  const [pagina, setPagina] = useState(1);
  const [paginaLib, setPaginaLib] = useState(1);
  const desde = previa.dados?.desde;
  const usos = useCarga(
    () => (desde ? get<Observacoes>(`/plataforma/liberacoes/observacoes?de=${desde}&pagina=${pagina}&por_pagina=10`) : Promise.resolve(undefined as never)),
    [desde, pagina],
  );
  const liberacoes = useCarga(() => get<Liberacoes>(`/plataforma/liberacoes?pagina=${paginaLib}&por_pagina=10`), [paginaLib]);
  const [janela, setJanela] = useState<Janela | null>(null);
  const toast = useToast();
  const nome = (c: string) => (c === "*" ? "Todos os serviços" : servicos.dados?.itens.find((s) => s.codigo === c)?.nome ?? "Serviço arquivado");
  const fechar = () => setJanela(null);
  const feito = (aviso: string) => {
    toast(aviso);
    setJanela(null);
    previa.recarregar();
    liberacoes.recarregar();
  };
  return (
    <Card classe="s12" titulo="Bloqueio de serviços" sub="Serviços que não estão no plano da empresa." plano>
      <Estado c={previa} linhas={4}>{(d) => (
        <div data-testid="bloqueio-servicos">
          <div className="sb-topo">
            <Chip tom={d.ativo ? "ok" : ""} apagado={!d.ativo}>{d.ativo ? "Ativado" : "Desativado"}</Chip>
            <p>
              {d.ativo
                ? "Empresas ativas não criam nem emitem nos serviços fora do plano. Consulta e exportação continuam disponíveis."
                : "Nenhuma empresa é afetada."}
            </p>
            <button className={`btn sm${d.ativo ? "" : " primary"}`} onClick={() => setJanela({ tipo: d.ativo ? "desativar" : "ativar" })}>{d.ativo ? "Desativar" : "Ativar"}</button>
          </div>
          <p className="note">Continuam disponíveis em todas as empresas: consulta, exportação, exclusão, cancelamento e encerramento; WhatsApp e Contabilidade/SPED; e, em Vendas online, a publicação, a sincronização e o faturamento.</p>
          <div className="sb-bloco">
            <h3>{d.ativo ? "Empresas com serviços bloqueados" : "Empresas que serão afetadas na ativação"} ({num(d.afetadas.length)})</h3>
            {d.afetadas.length === 0 ? <p className="note">Nenhuma empresa.</p> : (
              <ul className="sb-lista" data-testid="bloqueio-afetadas">
                {d.afetadas.map((e) => (
                  <li key={e.empresa_id}>
                    <div>
                      <b>{e.empresa}</b>
                      <small>{e.servicos.map((s) => `${s.nome}: ${num(s.usos)} ${s.usos === 1 ? "uso" : "usos"}`).join(" · ")}</small>
                    </div>
                    <button className="btn sm" aria-label={`Liberar serviço para ${e.empresa}`} onClick={() => setJanela({ tipo: "conceder", empresa: e })}>Liberar serviço</button>
                  </li>
                ))}
              </ul>
            )}
            <p className="note">Usos contados desde {dia(d.desde)}. Empresas com todos os serviços no plano ou liberados: {num(d.cobertas)}.</p>
            <h3>Empresas isentas do bloqueio ({num(d.isentas.length)})</h3>
            {d.isentas.length === 0 ? <p className="note">Nenhuma empresa.</p> : (
              <ul className="sb-lista" data-testid="bloqueio-isentas">
                {d.isentas.map((e) => (
                  <li key={e.empresa_id}><div><b>{e.empresa}</b><small>{ISENCAO[e.motivo]}</small></div></li>
                ))}
              </ul>
            )}
            <h3>Liberações de serviço vigentes</h3>
            <Estado c={liberacoes} linhas={2}>{(l) => (l.itens.length === 0 ? <p className="note">Nenhuma liberação.</p> : (
              <>
                <ul className="sb-lista" data-testid="bloqueio-liberacoes">
                  {l.itens.map((x) => (
                    <li key={x.id}>
                      <div>
                        <b>{x.empresa} · {nome(x.servico)}</b>
                        <small>{ORIGEM[x.origem]}{x.ate ? ` · até ${dia(x.ate)}` : " · sem prazo"} · {x.motivo}</small>
                      </div>
                      <button className="btn sm" aria-label={`Retirar liberação de ${nome(x.servico)} de ${x.empresa}`} onClick={() => setJanela({ tipo: "retirar", liberacao: x })}>Retirar liberação</button>
                    </li>
                  ))}
                </ul>
                <Paginas pagina={paginaLib} total={l.total} porPagina={l.por_pagina} mudar={setPaginaLib} rotulo="liberações" />
              </>
            ))}</Estado>
          </div>
          <div className="sb-bloco">
            <h3>Usos de serviços fora do plano nos últimos 30 dias</h3>
            <Estado c={usos} linhas={3}>{(u) => (u.itens.length === 0 ? <p className="note">Nenhum uso observado.</p> : (
              <>
                <div className="tw stack">
                  <table className="tbl-cards" data-testid="bloqueio-usos">
                    <thead><tr><th>Empresa</th><th>Serviço</th><th>Origem</th><th>Data</th><th className="r">Usos</th></tr></thead>
                    <tbody>
                      {u.itens.map((o) => (
                        <tr key={`${o.empresa_id}-${o.servico}-${o.canal}-${o.dia}`}>
                          <td><b>{o.empresa}</b></td>
                          <td data-l="Serviço">{nome(o.servico)}</td>
                          <td data-l="Origem">{CANAL[o.canal]}</td>
                          <td data-l="Data">{dia(o.dia)}</td>
                          <td data-l="Usos" className="r num">{num(o.contagem)}</td>
                        </tr>
                      ))}
                    </tbody>
                  </table>
                </div>
                <Paginas pagina={pagina} total={u.total} porPagina={u.por_pagina} mudar={setPagina} rotulo="usos" />
              </>
            ))}</Estado>
          </div>
          {janela?.tipo === "ativar" ? <Ativar previa={d} recarregar={previa.recarregar} fechar={fechar} feito={feito} /> : null}
          {janela?.tipo === "desativar" ? (
            <ModalMotivo id="m-bloqueio-desativar" titulo="Desativar o bloqueio de serviços" botao="Desativar bloqueio" texto="Todas as empresas voltam a criar e emitir em todos os serviços."
              fechar={fechar} aoConfirmar={async (motivo) => {
                await post("/plataforma/liberacoes/bloqueio/desativar", { motivo });
                feito("Bloqueio de serviços desativado");
              }} />
          ) : null}
          {janela?.tipo === "conceder" ? <Conceder empresa={janela.empresa} fechar={fechar} feito={feito} /> : null}
          {janela?.tipo === "retirar" ? (
            <ModalMotivo id="m-bloqueio-retirar" titulo="Retirar a liberação" botao="Retirar liberação" perigo
              texto={`${janela.liberacao.empresa}: ${nome(janela.liberacao.servico)} passa a valer somente pelo plano.`}
              fechar={fechar} aoConfirmar={async (motivo) => {
                await post(`/plataforma/liberacoes/${janela.liberacao.id}/retirar`, { motivo });
                feito("Liberação retirada");
              }} />
          ) : null}
        </div>
      )}</Estado>
    </Card>
  );
}

function Paginas({ pagina, total, porPagina, mudar, rotulo }: { pagina: number; total: number; porPagina: number; mudar: (n: number) => void; rotulo: string }) {
  const paginas = Math.max(1, Math.ceil(total / porPagina));
  if (paginas === 1 && pagina === 1) return null;
  return (
    <div className="sb-paginas">
      <button className="btn sm" aria-label={`Página anterior de ${rotulo}`} disabled={pagina <= 1} onClick={() => mudar(pagina - 1)}>Anterior</button>
      <span className="note">Página {num(pagina)} de {num(paginas)}</span>
      <button className="btn sm" aria-label={`Próxima página de ${rotulo}`} disabled={pagina >= paginas} onClick={() => mudar(pagina + 1)}>Próxima</button>
    </div>
  );
}

function Ativar({ previa, recarregar, fechar, feito }: { previa: PreviaBloqueio; recarregar: () => void; fechar: () => void; feito: (aviso: string) => void }) {
  const [codigo, setCodigo] = useState("");
  const [ciente, setCiente] = useState(false);
  return (
    <ModalForm id="m-bloqueio-ativar" titulo="Ativar o bloqueio de serviços" botao="Ativar bloqueio" perigo pronto={ciente && codigo.trim().length >= 6} fechar={fechar}
      texto={`${quantas(previa.afetadas.length)} deixam de criar e emitir nos serviços fora do plano. Consulta e exportação continuam disponíveis.`}
      enviar={async (motivo) => {
        try {
          await post("/plataforma/liberacoes/bloqueio/ativar", { motivo, codigo: codigo.trim(), ciente, versao: previa.versao });
        } catch (e) {
          // a lista mudou: recarrega para conferir de novo, e a confirmação precisa ser marcada outra vez
          if (e instanceof ApiError && e.ehProblema("bloqueio-previa-mudou")) {
            setCiente(false);
            recarregar();
          }
          throw e;
        }
        feito("Bloqueio de serviços ativado");
      }}>
      {(erros) => (
        <>
          <ul className="pl-afetadas pl-cheio">
            {previa.afetadas.map((e) => (
              <li key={e.empresa_id}><b>{e.empresa}</b><span>{e.servicos.map((s) => s.nome).join(", ")}</span></li>
            ))}
          </ul>
          <label className="pl-marca pl-cheio"><input type="checkbox" name="ciente" checked={ciente} onChange={(e) => setCiente(e.target.checked)} />A lista de empresas afetadas foi conferida</label>
          {/* Enter no código não envia a janela: a ativação é só pelo botão */}
          <Texto nome="codigo" rotulo="Código do aplicativo autenticador" erros={erros} inteiro valor={codigo} mudar={setCodigo} inputMode="numeric" maxLength={6}
            onKeyDown={(e) => { if (e.key === "Enter") e.preventDefault(); }} />
        </>
      )}
    </ModalForm>
  );
}

function Conceder({ empresa, fechar, feito }: { empresa: PreviaBloqueio["afetadas"][number]; fechar: () => void; feito: (aviso: string) => void }) {
  const [servico, setServico] = useState(empresa.servicos[0]?.codigo ?? "*");
  const [ate, setAte] = useState("");
  return (
    <ModalForm id="m-bloqueio-conceder" titulo="Liberar serviço" botao="Liberar serviço" texto={empresa.empresa} fechar={fechar}
      enviar={async (motivo) => {
        await post("/plataforma/liberacoes", { empresa_id: empresa.empresa_id, servico, motivo, ...(ate ? { ate: `${ate}T23:59:59-03:00` } : {}) });
        feito("Serviço liberado");
      }}>
      {(erros) => (
        <>
          <Campo nome="servico" rotulo="Serviço" erros={erros} inteiro>
            {(p) => (
              <select className="sel" value={servico} onChange={(e) => setServico(e.target.value)} {...p}>
                {empresa.servicos.map((s) => <option key={s.codigo} value={s.codigo}>{s.nome}</option>)}
                <option value="*">Todos os serviços</option>
              </select>
            )}
          </Campo>
          <Texto nome="ate" rotulo="Liberado até (em branco: sem prazo)" erros={erros} inteiro valor={ate} mudar={setAte} type="date" />
        </>
      )}
    </ModalForm>
  );
}
