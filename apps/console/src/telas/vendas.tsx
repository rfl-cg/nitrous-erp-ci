import { useEffect, useState } from "react";
import { hojeISO } from "../../../web/src/lib/datas.ts";
import { decimalApi } from "@nitrous/numeros";
import { get, post, put } from "../api";
import { brl, data, num, paraCampo } from "../format";
import { Card, Chip, Esqueleto, Estado, Vazio, useCarga, useDebounce, useToast, type Tom } from "../ui";
import { CadastroPublicoCard } from "./cadastro-planos";
import { invalido } from "./custos";
import { QuemPediu } from "./ideias";
import { Campo, ErroDeCampo, ModalForm, Texto, useFocoDepois } from "./planos-form";
import { dia } from "./saude";
import type { Estagio, Interessado, Interessados, Origem, OrigemDoCliente, OrigensPagina } from "./vendas.tipos";
import "./saude.css";

// CD-40: interessados no Nitrous (com propostas e indicações), a origem de cada cliente e o cadastro público. Nada é enviado a ninguém.

const ORIGENS: Record<Origem, string> = { indicacao: "Indicação", site: "Site", anuncio: "Anúncio", evento: "Evento", contato_direto: "Contato direto", outro: "Outra" };
const ESTAGIOS: Record<Estagio, { rotulo: string; tom: Tom }> = {
  novo: { rotulo: "Novo", tom: "info" }, em_contato: { rotulo: "Em contato", tom: "info" }, proposta: { rotulo: "Proposta apresentada", tom: "warn" },
  fechado: { rotulo: "Convertido em cliente", tom: "ok" }, perdido: { rotulo: "Perdido", tom: "" },
};
const FILTROS = [["abertos", "Negociações em andamento"], ["proposta", "Com proposta apresentada"], ["fechado", "Convertidos em cliente"], ["perdido", "Negociações perdidas"], ["todos", "Todos os interessados"]] as const;
type Filtro = (typeof FILTROS)[number][0];
// motivos fixos: texto livre poderia levar nome ou telefone do interessado para a auditoria, que não é apagada
const MOTIVOS_DE_EXCLUSAO = { pedido_do_interessado: "Pedido do interessado", cadastro_duplicado: "Cadastro duplicado", cadastro_indevido: "Cadastro feito por engano" } as const;
const SITUACAO: Record<string, string> = { teste: "Em teste", ativa: "Ativa", suspensa: "Suspensa", cancelada: "Cancelada" };

// aba, estágio, busca e página ficam no endereço
const doEndereco = () => new URLSearchParams(location.hash.split("?")[1] ?? "");

type Alvo = { interessado?: Interessado; empresa?: OrigemDoCliente };

export function VendasTela() {
  const [aba, setAba] = useState<"interessados" | "origens">(() => (doEndereco().get("aba") === "origens" ? "origens" : "interessados"));
  const [estagio, setEstagio] = useState<Filtro>(() => FILTROS.find(([v]) => v === doEndereco().get("estagio"))?.[0] ?? "abertos");
  const [q, setQ] = useState(() => doEndereco().get("q") ?? "");
  const busca = useDebounce(q, 300);
  const [pagina, setPagina] = useState(() => Number(doEndereco().get("pagina")) || 1);
  useEffect(() => {
    const p = new URLSearchParams(Object.entries({ aba: aba === "origens" ? aba : "", estagio: estagio === "abertos" ? "" : estagio, q: busca, pagina: pagina > 1 ? String(pagina) : "" }).filter(([, v]) => v));
    history.replaceState(history.state, "", `#vendas${p.size ? `?${p}` : ""}`);
  }, [aba, estagio, busca, pagina]);
  const [alvo, setAlvo] = useState<Alvo | null>(null);
  const [volta, setVolta] = useState(0);
  const focar = useFocoDepois();
  const trocar = (v: typeof aba) => { setAba(v); setQ(""); setPagina(1); };
  const feito = () => { setAlvo(null); setVolta((n) => n + 1); focar("h-vendas"); };
  const abrir = async (o: OrigemDoCliente) => setAlvo({ empresa: o, interessado: o.interessado_id ? await get<Interessado>(`/plataforma/vendas/interessados/${o.interessado_id}`) : undefined });
  return (
    <section className="scr saude" aria-labelledby="h-vendas">
      <div className="page-head">
        <div><h1 id="h-vendas" tabIndex={-1}>Vendas do Nitrous</h1><p className="t2">Interessados, propostas, indicações e a origem de cada cliente.</p></div>
        <div className="actions"><button className="btn primary" onClick={() => setAlvo({})}>Cadastrar interessado</button></div>
      </div>
      <Card titulo={aba === "interessados" ? "Interessados no Nitrous" : "Origem dos clientes"} plano>
        <div className="toolbar">
          <div className="seg" role="group" aria-label="Lista exibida">
            <button type="button" aria-pressed={aba === "interessados"} onClick={() => trocar("interessados")}>Interessados</button>
            <button type="button" aria-pressed={aba === "origens"} onClick={() => trocar("origens")}>Origem dos clientes</button>
          </div>
          <input className="in" type="search" name="q" autoComplete="off" placeholder={aba === "interessados" ? "Nome, telefone ou e-mail…" : "Buscar empresa…"}
            aria-label={aba === "interessados" ? "Buscar interessado" : "Buscar empresa"} value={q} onChange={(e) => { setQ(e.target.value); setPagina(1); }} />
          {aba === "interessados" ? (
            <select className="sel" aria-label="Estágio da negociação" value={estagio} onChange={(e) => { setEstagio(e.target.value as Filtro); setPagina(1); }}>
              {FILTROS.map(([v, r]) => <option key={v} value={v}>{r}</option>)}
            </select>
          ) : null}
        </div>
        {aba === "interessados"
          ? <ListaDeInteressados busca={busca} estagio={estagio} pagina={pagina} setPagina={setPagina} volta={volta} editar={(x) => setAlvo({ interessado: x })} limpar={() => { setQ(""); setEstagio("abertos"); }} />
          : <ListaDeOrigens busca={busca} pagina={pagina} setPagina={setPagina} volta={volta} informar={abrir} limpar={() => setQ("")} />}
      </Card>
      <CadastroPublicoCard />
      <p className="note nota-rodape">Os dados dos interessados ficam armazenados apenas no console, visíveis somente para o dono do Nitrous. A exclusão do cadastro remove nome, telefone e e-mail. Nenhuma mensagem é enviada.</p>
      {alvo ? <Ficha alvo={alvo} fechar={() => setAlvo(null)} feito={feito} /> : null}
    </section>
  );
}

function Paginacao({ d, setPagina }: { d: { page: number; per_page: number; total: number }; setPagina: (n: number) => void }) {
  if (d.total <= d.per_page) return null;
  return (
    <div className="pager">
      <span className="grow num">Página {d.page} de {Math.ceil(d.total / d.per_page)}</span>
      <button className="btn sm" disabled={d.page <= 1} onClick={() => setPagina(d.page - 1)}>Anterior</button>
      <button className="btn sm" disabled={d.page * d.per_page >= d.total} onClick={() => setPagina(d.page + 1)}>Próxima</button>
    </div>
  );
}

// a página pedida pode ter ficado vazia depois de excluir: vai para a última com conteúdo
function useUltimaPagina(d: { page: number; per_page: number; total: number; items: unknown[] } | undefined, pagina: number, setPagina: (n: number) => void) {
  useEffect(() => {
    if (d && d.page === pagina && d.items.length === 0 && d.total > 0) setPagina(Math.ceil(d.total / d.per_page));
  }, [d, pagina, setPagina]);
}

function ListaDeInteressados({ busca, estagio, pagina, setPagina, volta, editar, limpar }: {
  busca: string; estagio: Filtro; pagina: number; setPagina: (n: number) => void; volta: number; editar: (x: Interessado) => void; limpar: () => void;
}) {
  const c = useCarga(() => {
    const p = new URLSearchParams({ estagio, page: String(pagina), per_page: "25" });
    if (busca) p.set("q", busca);
    return get<Interessados>("/plataforma/vendas/interessados?" + p);
  }, [busca, estagio, pagina, volta]);
  useUltimaPagina(c.dados, pagina, setPagina);
  return (
    <Estado c={c} linhas={5}>{(d) => d.items.length === 0 && d.total > 0 ? <div className="card-b"><Esqueleto linhas={5} /></div> : d.items.length === 0 ? (
      <div className="card-b">
        <Vazio titulo={busca || estagio !== "abertos" ? "Nenhum interessado encontrado" : "Nenhum interessado em andamento"}
          texto={busca || estagio !== "abertos" ? "Altere a busca ou o estágio." : "Cadastre quem demonstrou interesse no Nitrous."}>
          {busca || estagio !== "abertos" ? <button className="btn sm" onClick={limpar}>Limpar filtros</button> : null}
        </Vazio>
      </div>
    ) : (
      <>
        <p className="card-b note num">Negociações em andamento: {num(d.contagem.abertos)} · Com proposta apresentada: {num(d.contagem.proposta)} · Convertidos em cliente: {num(d.contagem.fechados)} · Interessados por indicação: {num(d.contagem.indicados)}</p>
        <div className="tw stack cartoes-largos">
          <table className="tbl-cards">
            <thead><tr><th>Interessado</th><th>Estágio</th><th>Origem</th><th>Valor mensal proposto</th><th>Próximo contato</th><th><span className="sr">Ações</span></th></tr></thead>
            <tbody>{d.items.map((x) => (
              <tr key={x.id}>
                <td><b className="saude-nome">{x.nome}</b><span className="sub">{[x.contato, x.telefone, x.email].filter(Boolean).join(" · ") || "Sem contato informado"}</span></td>
                <td data-l="Estágio"><Chip tom={ESTAGIOS[x.estagio].tom}>{ESTAGIOS[x.estagio].rotulo}</Chip>{x.empresa_nome ? <span className="sub">{x.empresa_nome}</span> : null}</td>
                <td data-l="Origem">{ORIGENS[x.origem]}{x.indicado_por_nome ? <span className="sub">Indicação de {x.indicado_por_nome}</span> : null}</td>
                <td data-l="Valor mensal proposto" className="num">{x.valor_proposta ? brl(Number(x.valor_proposta)) : "—"}</td>
                <td data-l="Próximo contato">{x.proximo_contato ? dia(x.proximo_contato) : "—"}</td>
                <td className="largo"><button className="btn sm" aria-label={`Abrir cadastro de ${x.nome}`} onClick={() => editar(x)}>Abrir cadastro</button></td>
              </tr>
            ))}</tbody>
          </table>
        </div>
        <Paginacao d={d} setPagina={setPagina} />
      </>
    )}</Estado>
  );
}

function ListaDeOrigens({ busca, pagina, setPagina, volta, informar, limpar }: {
  busca: string; pagina: number; setPagina: (n: number) => void; volta: number; informar: (o: OrigemDoCliente) => Promise<void>; limpar: () => void;
}) {
  const toast = useToast();
  const c = useCarga(() => {
    const p = new URLSearchParams({ page: String(pagina), per_page: "25" });
    if (busca) p.set("q", busca);
    return get<OrigensPagina>("/plataforma/vendas/origens?" + p);
  }, [busca, pagina, volta]);
  useUltimaPagina(c.dados, pagina, setPagina);
  return (
    <Estado c={c} linhas={5}>{(d) => d.items.length === 0 && d.total > 0 ? <div className="card-b"><Esqueleto linhas={5} /></div> : d.items.length === 0 ? (
      <div className="card-b">
        <Vazio titulo="Nenhuma empresa encontrada" texto={busca ? "Altere a busca." : "As empresas aparecem aqui depois do cadastro."}>
          {busca ? <button className="btn sm" onClick={limpar}>Limpar busca</button> : null}
        </Vazio>
      </div>
    ) : (
      <>
        <div className="tw stack cartoes-largos">
          <table className="tbl-cards">
            <thead><tr><th>Empresa</th><th>Origem do cliente</th><th>Indicações feitas</th><th><span className="sr">Ações</span></th></tr></thead>
            <tbody>{d.items.map((o) => (
              <tr key={o.empresa_id}>
                <td><b className="saude-nome">{o.empresa}</b><span className="sub">{SITUACAO[o.situacao] ?? o.situacao} · cadastro em {data(o.criada_em)}</span></td>
                <td data-l="Origem do cliente">{o.origem ? ORIGENS[o.origem] : "Não informada"}{o.indicado_por ? <span className="sub">Indicação de {o.indicado_por}</span> : null}</td>
                <td data-l="Indicações feitas" className="num">{num(o.indicacoes)}</td>
                <td className="largo"><button className="btn sm" aria-label={`${o.origem ? "Alterar" : "Informar"} a origem de ${o.empresa}`}
                  onClick={() => informar(o).catch(() => toast("Não foi possível abrir o cadastro."))}>{o.origem ? "Alterar origem" : "Informar origem"}</button></td>
              </tr>
            ))}</tbody>
          </table>
        </div>
        <Paginacao d={d} setPagina={setPagina} />
      </>
    )}</Estado>
  );
}

function Ficha({ alvo, fechar, feito }: { alvo: Alvo; fechar: () => void; feito: () => void }) {
  const toast = useToast();
  const x = alvo.interessado;
  const empresa = alvo.empresa;
  const [f, setF] = useState(() => ({
    nome: x?.nome ?? empresa?.empresa ?? "", contato: x?.contato ?? "", telefone: x?.telefone ?? "", email: x?.email ?? "",
    origem: x?.origem ?? ("" as Origem | ""), estagio: x?.estagio ?? ((empresa ? "fechado" : "novo") as Estagio),
    valor: paraCampo(x?.valor_proposta ?? ""), observacao: x?.observacao ?? "", proximo: x?.proximo_contato ?? "", indicadoPor: x?.indicado_por ?? "",
  }));
  const muda = (campo: keyof typeof f) => (v: string) => setF((a) => ({ ...a, [campo]: v }));
  const ligada = x?.empresa_id ?? empresa?.empresa_id;
  const [indicador, setIndicador] = useState(() => (x?.indicado_por_empresa_id ? [{ id: x.indicado_por_empresa_id, nome: x.indicado_por_nome ?? "Cliente" }] : []));
  const [cliente, setCliente] = useState(() => (ligada ? [{ id: ligada, nome: x?.empresa_nome || empresa?.empresa || "Empresa" }] : []));
  // o mesmo identificador em todas as tentativas desta janela: repetir o envio não grava duas vezes
  const [id] = useState(() => crypto.randomUUID());
  const [excluindo, setExcluindo] = useState(false);
  const [motivo, setMotivo] = useState("");
  return (
    <>
      <ModalForm id="m-interessado" larga titulo={x ? "Cadastro do interessado" : empresa ? "Informar a origem do cliente" : "Cadastrar interessado"}
        botao="Salvar cadastro" semMotivo aviso="O registro é incluído na auditoria, sem os dados pessoais." fechar={fechar} falha="Não foi possível salvar. Tente novamente."
        enviar={async () => {
          const erros: Record<string, string> = {};
          if (f.nome.trim().length < 2) erros.nome = "Informe o nome do interessado.";
          if (!f.origem) erros.origem = "Selecione como conheceu o Nitrous.";
          if (invalido(f.valor)) erros.valor_proposta = "Informe um valor em reais, como 199,90.";
          if (Object.keys(erros).length) throw new ErroDeCampo(erros);
          const corpo = {
            nome: f.nome.trim(), contato: f.contato.trim(), telefone: f.telefone.trim(), email: f.email.trim(), origem: f.origem, estagio: f.estagio,
            valor_proposta: decimalApi(f.valor), observacao: f.observacao.trim(), indicado_por: f.origem === "indicacao" && !indicador.length ? f.indicadoPor.trim() : "",
            ...(f.proximo ? { proximo_contato: f.proximo } : {}),
            ...(f.origem === "indicacao" && indicador[0] ? { indicado_por_empresa_id: indicador[0].id } : {}),
            ...(cliente[0] ? { empresa_id: cliente[0].id } : {}),
          };
          if (x) await put(`/plataforma/vendas/interessados/${x.id}`, { ...corpo, versao: x.atualizado_em });
          else await post("/plataforma/vendas/interessados", { ...corpo, id });
          toast("Cadastro salvo");
          feito();
        }}
        depois={() => x ? (
          <div className="pl-cheio"><button type="button" className="btn danger" onClick={() => setExcluindo(true)}>Excluir cadastro</button></div>
        ) : null}>
        {(erros) => (
          <>
            <Texto nome="nome" rotulo="Nome da empresa ou da pessoa" erros={erros} inteiro data-foco maxLength={120} valor={f.nome} mudar={muda("nome")} />
            <Texto nome="contato" rotulo="Pessoa de contato" erros={erros} maxLength={120} valor={f.contato} mudar={muda("contato")} />
            <Texto nome="telefone" rotulo="Telefone" erros={erros} type="tel" inputMode="tel" maxLength={30} valor={f.telefone} mudar={muda("telefone")} />
            <Texto nome="email" rotulo="E-mail" erros={erros} type="email" inputMode="email" maxLength={254} valor={f.email} mudar={muda("email")} />
            <Campo nome="origem" rotulo="Como conheceu o Nitrous" erros={erros}>
              {(p) => <select className="sel" value={f.origem} onChange={(e) => muda("origem")(e.target.value)} {...p}><option value="" disabled>Selecione…</option>{Object.entries(ORIGENS).map(([v, r]) => <option key={v} value={v}>{r}</option>)}</select>}
            </Campo>
            {f.origem === "indicacao" ? (
              <>
                <div className="pl-cheio" style={{ display: "grid", gap: 8 }}>
                  <QuemPediu id="interessado-indicador" rotulo="Cliente que indicou" unica empresas={indicador} mudar={setIndicador} />
                </div>
                {indicador.length ? null : <Texto nome="indicado_por" rotulo="Indicação de outra pessoa (opcional)" erros={erros} inteiro maxLength={120} valor={f.indicadoPor} mudar={muda("indicadoPor")} />}
              </>
            ) : null}
            <Campo nome="estagio" rotulo="Estágio da negociação" erros={erros}>
              {(p) => <select className="sel" value={f.estagio} onChange={(e) => muda("estagio")(e.target.value)} {...p}>{Object.entries(ESTAGIOS).map(([v, r]) => <option key={v} value={v}>{r.rotulo}</option>)}</select>}
            </Campo>
            <Texto nome="valor_proposta" rotulo="Valor mensal proposto (R$)" erros={erros} inputMode="decimal" maxLength={14} valor={f.valor} mudar={muda("valor")} />
            <Texto nome="proximo_contato" rotulo="Próximo contato (opcional)" erros={erros} type="date" min={x?.proximo_contato && x.proximo_contato < hojeISO() ? undefined : hojeISO()} valor={f.proximo} mudar={muda("proximo")} />
            <div className="pl-cheio" style={{ display: "grid", gap: 8 }}>
              <QuemPediu id="interessado-cliente" rotulo="Empresa cliente em que se transformou (opcional)" unica empresas={cliente} mudar={setCliente} />
              {erros.empresa_id ? <span className="form-err">{erros.empresa_id}</span> : null}
            </div>
            <Campo nome="observacao" rotulo="Observação" erros={erros} inteiro>
              {(p) => <textarea className="ta" maxLength={1000} value={f.observacao} onChange={(e) => muda("observacao")(e.target.value)} {...p} />}
            </Campo>
          </>
        )}
      </ModalForm>
      {excluindo && x ? (
        <ModalForm id="m-interessado-excluir" titulo="Excluir o cadastro" perigo botao="Excluir cadastro" semMotivo
          texto={<>Nome, telefone e e-mail de <b className="saude-nome">{x.nome}</b> serão excluídos. Não há como desfazer.</>} fechar={() => { setExcluindo(false); setMotivo(""); }}
          enviar={async () => {
            if (!motivo) throw new ErroDeCampo({ motivo: "Selecione o motivo da exclusão." });
            await post(`/plataforma/vendas/interessados/${x.id}/excluir`, { motivo });
            toast("Cadastro excluído");
            setExcluindo(false);
            feito();
          }}>
          {(erros) => (
            <Campo nome="motivo" rotulo="Motivo da exclusão" erros={erros} inteiro>
              {(p) => <select className="sel" data-foco value={motivo} onChange={(e) => setMotivo(e.target.value)} {...p}><option value="" disabled>Selecione…</option>{Object.entries(MOTIVOS_DE_EXCLUSAO).map(([v, r]) => <option key={v} value={v}>{r}</option>)}</select>}
            </Campo>
          )}
        </ModalForm>
      ) : null}
    </>
  );
}
