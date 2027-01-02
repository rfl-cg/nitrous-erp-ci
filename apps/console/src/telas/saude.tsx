import { useEffect, useState } from "react";
import { hojeISO } from "../../../web/src/lib/datas.ts";
import { get, post } from "../api";
import { data, dataHora, num, relativo } from "../format";
import { Card, Chip, Esqueleto, Estado, Vazio, useCarga, useDebounce, useToast, type Tom } from "../ui";
import { Campo, ErroDeCampo, ModalForm, useFocoDepois } from "./planos-form";
import type { ClienteSaude, ContatosPagina, Faixa, SaudeDosClientes } from "./saude.tipos";
import "./saude.css";

// CD-38: quem precisa de contato hoje e por quê. A nota e as regras vêm do servidor; o pagamento não entra enquanto não houver cobrança.

const FILTROS = [["hoje", "Hoje", "Contatos sugeridos para hoje"], ["risco", "Em risco", "Empresas em risco"], ["todos", "Todas", "Todas as empresas"]] as const;
type Filtro = (typeof FILTROS)[number][0];
const FAIXA: Record<Faixa, { tom: Tom; rotulo: string }> = { boa: { tom: "ok", rotulo: "Saudável" }, atencao: { tom: "warn", rotulo: "Atenção" }, risco: { tom: "bad", rotulo: "Em risco" } };
const VAZIO: Record<Filtro, [string, string]> = {
  hoje: ["Nenhum contato sugerido para hoje", "Nenhuma empresa precisa de contato hoje."],
  risco: ["Nenhuma empresa em risco", "Nenhuma empresa tem nota abaixo de 40."],
  todos: ["Nenhuma empresa em teste ou ativa", "As empresas aparecem aqui depois do cadastro."],
};

// data sem hora («AAAA-MM-DD»): o meio-dia evita que o fuso mude o dia
export const dia = (ymd: string) => data(`${ymd}T12:00:00-03:00`);

function tempoDeCasa(c: ClienteSaude): string {
  if (c.situacao === "teste") return "Em teste";
  const meses = Math.floor((Date.now() - new Date(c.criada_em).getTime()) / (30 * 86400_000));
  return meses < 1 ? "Cliente há menos de 1 mês" : `Cliente há ${meses} ${meses === 1 ? "mês" : "meses"}`;
}

// filtro, busca e página ficam no endereço: recarregar ou voltar não os perde
const doEndereco = () => new URLSearchParams(location.hash.split("?")[1] ?? "");

export function SaudeTela() {
  const [filtro, setFiltro] = useState<Filtro>(() => FILTROS.find(([v]) => v === doEndereco().get("filtro"))?.[0] ?? "hoje");
  const [q, setQ] = useState(() => doEndereco().get("q") ?? "");
  const busca = useDebounce(q, 300);
  const [pagina, setPagina] = useState(() => Number(doEndereco().get("pagina")) || 1);
  const [alvo, setAlvo] = useState<ClienteSaude | null>(null);
  useEffect(() => {
    const p = new URLSearchParams(Object.entries({ filtro: filtro === "hoje" ? "" : filtro, q: busca, pagina: pagina > 1 ? String(pagina) : "" }).filter(([, v]) => v));
    history.replaceState(history.state, "", `#saude${p.size ? `?${p}` : ""}`);
  }, [filtro, busca, pagina]);
  const c = useCarga(() => {
    const p = new URLSearchParams({ filtro, page: String(pagina), per_page: "25" });
    if (busca) p.set("q", busca);
    return get<SaudeDosClientes>("/plataforma/clientes/saude?" + p);
  }, [filtro, busca, pagina], 300_000);
  // a página pedida pode ter ficado sem empresas (contato registrado, endereço antigo): vai para a última com conteúdo
  const alem = !!c.dados && c.dados.page === pagina && c.dados.items.length === 0 && c.dados.total > 0;
  useEffect(() => {
    if (alem) setPagina(Math.ceil(c.dados!.total / c.dados!.per_page));
  }, [alem, c.dados]);
  // depois de salvar, a linha pode sair da lista junto com o botão que abriu a janela
  const focar = useFocoDepois();
  const titulo = FILTROS.find(([v]) => v === filtro)![2];
  return (
    <section className="scr saude" aria-labelledby="h-saude">
      <div className="page-head"><div><h1 id="h-saude" tabIndex={-1}>Saúde dos clientes</h1><p className="t2">Empresas que precisam de contato e o motivo.</p></div></div>
      <Card titulo={titulo} plano>
        <div className="toolbar">
          <input className="in" type="search" name="q" autoComplete="off" placeholder="Buscar empresa…" aria-label="Buscar empresa" value={q} onChange={(e) => { setQ(e.target.value); setPagina(1); }} />
          <div className="seg" role="group" aria-label="Empresas exibidas">
            {FILTROS.map(([v, rotulo]) => (
              <button key={v} type="button" aria-pressed={filtro === v} onClick={() => { setFiltro(v); setPagina(1); }}>{rotulo}{c.dados ? ` (${num(c.dados.contagem[v])})` : ""}</button>
            ))}
          </div>
        </div>
        <Estado c={c} linhas={5}>{(s) => s.items.length === 0 && s.total > 0 ? <div className="card-b"><Esqueleto linhas={5} /></div> : s.items.length === 0 ? (
          <div className="card-b">
            <Vazio titulo={busca ? "Nenhuma empresa encontrada" : VAZIO[filtro][0]} texto={busca ? "Altere a busca ou as empresas exibidas." : VAZIO[filtro][1]}>
              {busca ? <button className="btn sm" onClick={() => { setQ(""); setPagina(1); }}>Limpar busca</button> : null}
            </Vazio>
          </div>
        ) : (
          <>
            <div className="tw stack">
              <table className="tbl-cards">
                <thead><tr><th>Empresa</th><th>Nota</th><th>Motivo</th><th>Último acesso</th><th>Próxima ação</th><th><span className="sr">Ações</span></th></tr></thead>
                <tbody>{s.items.map((e) => (
                  <tr key={e.empresa_id}>
                    <td><b className="saude-nome">{e.empresa}</b><span className="sub">{tempoDeCasa(e)}</span></td>
                    <td data-l="Nota"><Chip tom={FAIXA[e.faixa].tom}><span className="num">{e.nota}</span> · {FAIXA[e.faixa].rotulo}</Chip></td>
                    <td data-l="Motivo" className="largo">{e.motivos.length ? e.motivos.join(" · ") : "Sem pendências"}</td>
                    <td data-l="Último acesso">{relativo(e.ultimo_acesso)}</td>
                    <td data-l="Próxima ação">{e.proxima_acao ?? "—"}{e.proximo_contato ? <span className="sub">Próximo contato: {dia(e.proximo_contato)}</span> : null}</td>
                    <td className="largo"><span className="saude-acoes"><button className="btn sm" aria-label={`Registrar contato com ${e.empresa}`} onClick={() => setAlvo(e)}>Registrar contato</button>
                      <a className="btn sm" href={`#implantacao?empresa=${e.empresa_id}`} aria-label={`Ver a implantação de ${e.empresa}`}>Ver implantação</a></span></td>
                  </tr>
                ))}</tbody>
              </table>
            </div>
            {s.total > s.per_page ? (
              <div className="pager">
                <span className="grow num">Página {s.page} de {Math.ceil(s.total / s.per_page)}</span>
                <button className="btn sm" disabled={s.page <= 1} onClick={() => setPagina(s.page - 1)}>Anterior</button>
                <button className="btn sm" disabled={s.page * s.per_page >= s.total} onClick={() => setPagina(s.page + 1)}>Próxima</button>
              </div>
            ) : null}
          </>
        )}</Estado>
      </Card>
      {c.dados ? (
        <Card titulo="Cálculo da nota">
          <p className="t2">Toda empresa em teste ou ativa começa com 100 pontos e perde pontos por motivo. Acima de 70: saudável. De 40 a 70: atenção. Abaixo de 40: em risco.</p>
          <ul className="saude-regras">{c.dados.regras.map((r) => <li key={r.motivo}><span>{r.motivo}</span><span className="num">−{r.pontos}</span></li>)}</ul>
          <p className="note">As regras de uso comparam os últimos 14 dias com os 14 anteriores e exigem pelo menos 28 dias de cadastro e 20 ações no período anterior; sem isso, vale apenas o uso parado há mais de 14 dias. A atividade registrada no sistema também conta como acesso.</p>
          <p className="note">Contatos sugeridos para hoje: nota até 70, crescimento de uso de 50% ou mais, ou próximo contato marcado para hoje ou antes. Sai da lista quem já teve contato hoje ou tem contato marcado adiante. A situação de pagamento não entra na nota.</p>
        </Card>
      ) : null}
      {alvo ? <Contato empresa={alvo} fechar={() => setAlvo(null)} feito={() => { setAlvo(null); c.recarregar(); focar("h-saude"); }} /> : null}
    </section>
  );
}

/** Registro de contato e histórico da empresa (CD-38); a implantação guiada (CD-39) anota a ajuda aqui. */
export function Contato({ empresa, fechar, feito }: { empresa: Pick<ClienteSaude, "empresa_id" | "empresa">; fechar: () => void; feito: () => void }) {
  const toast = useToast();
  const [resumo, setResumo] = useState("");
  const [proximo, setProximo] = useState("");
  // o mesmo identificador em todas as tentativas desta janela: repetir o envio não grava duas vezes
  const [id] = useState(() => crypto.randomUUID());
  const url = `/plataforma/clientes/${empresa.empresa_id}/contatos`;
  const historico = useCarga(() => get<ContatosPagina>(url), [url]);
  return (
    <ModalForm id="m-contato" titulo="Registrar contato" texto={<>A anotação fica no histórico de <b className="saude-nome">{empresa.empresa}</b>.</>}
      botao="Salvar contato" semMotivo aviso="O registro é incluído na auditoria." fechar={fechar} falha="Não foi possível salvar o contato. Tente novamente."
      enviar={async () => {
        if (resumo.trim().length < 10) throw new ErroDeCampo({ resumo: "Informe o resumo do contato, com pelo menos 10 caracteres." });
        await post(url, { id, resumo: resumo.trim(), ...(proximo ? { proximo_contato: proximo } : {}) });
        toast("Contato registrado");
        feito();
      }}
      depois={() => (
        <div className="pl-cheio saude-historico">
          <h3>Contatos anteriores</h3>
          <Estado c={historico} linhas={2}>{(h) => h.items.length === 0 ? <p className="note">Nenhum contato registrado.</p> : (
            <>
              <ul>{h.items.map((x) => (
                <li key={x.id}>
                  <span className="sub">{dataHora(x.criado_em)} · {x.autor}{x.proximo_contato ? ` · Próximo contato: ${dia(x.proximo_contato)}` : ""}</span>
                  <p>{x.resumo}</p>
                </li>
              ))}</ul>
              {h.total > h.items.length ? <p className="note">Exibidos os {num(h.items.length)} contatos mais recentes de {num(h.total)}.</p> : null}
            </>
          )}</Estado>
        </div>
      )}>
      {(erros) => (
        <>
          <Campo nome="resumo" rotulo="Resumo do contato" erros={erros} inteiro>
            {(p) => <textarea className="ta" data-foco maxLength={1000} value={resumo} onChange={(e) => setResumo(e.target.value)} {...p} />}
          </Campo>
          <Campo nome="proximo_contato" rotulo="Próximo contato (opcional)" erros={erros} inteiro>
            {(p) => <input className="in" type="date" min={hojeISO()} value={proximo} onChange={(e) => setProximo(e.target.value)} {...p} />}
          </Campo>
        </>
      )}
    </ModalForm>
  );
}
