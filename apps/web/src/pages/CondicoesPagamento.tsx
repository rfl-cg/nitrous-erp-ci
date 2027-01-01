import { useLinhasComId } from "../lib/useLinhasComId";
import { ehStatus, msgErro, errosDeCampos, temErrosDeCampo, msgErroLeitura } from "../lib/erro";
import { detalheNaoEncontrado, ErroCarregar, erroDoDetalhe } from "../ui/ErroCarregar";
import { acaoConflitoDeEdicao } from "../lib/versao-edicao";
import { useSaidaSegura } from "../lib/saida-segura";
import "./condicoes-pagamento.css";
import { ApiError, type Schemas } from "@nitrous/api-client";
import { CopySimple, PencilSimple, Plus, Trash } from "@phosphor-icons/react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { Link, useNavigate } from "@tanstack/react-router";
import { useModoUI } from "../shell/modo-ui";
import { useEffect, useMemo, useRef, useState } from "react";
import { brl, contagem, plural } from "../lib/format";
import { NOMES_DIA_SEMANA } from "../lib/datas";
import { api, useCan } from "../lib/session";
import { Empty, Field, Input, Select, Spinner, Switch, useToast, ThAcoes } from "../ui/ui";
import { useDebouncedValor } from "../lib/debounce";
import { dataBRd, hoje } from "./estoque/comum";
import { descontoTexto, percentuaisTexto, prazosTexto, type CondicaoPag } from "./financeiro/condicoes";
import { Head } from "./Configuracoes";
import { apiNum, arred, n2, numeroAte, numeroEntre, parseNum } from "../lib/numeros";
import { SELETOR_ERRO_COM_MENSAGEM, useIrParaErro } from "../lib/ir-para-erro";
import { dataIsoValida } from "../lib/validacao";
import { ComMicrofone } from "../ui/Microfone";

// OE-11: condições de pagamento configuráveis (30/60/90, entrada + parcelas, fora o mês, dia fixo) com simulação e desconto por antecipação.

export function CondicoesPagamento() {
  const toast = useToast();
  const qc = useQueryClient();
  const can = useCan();
  const nav = useNavigate();
  const [busca, setBusca] = useState("");
  const q = useDebouncedValor(busca, 250);
  const { data, isPending, error } = useQuery({ queryKey: ["condicoes-pagamento", "config", q], queryFn: () => api.call(api.client.GET("/financeiro/condicoes-pagamento", { params: { query: { busca: q || undefined } } })) });
  const podeCriar = can("financeiro.auxiliares.criar");
  const podeEditar = can("financeiro.auxiliares.editar");

  async function duplicar(c: CondicaoPag) {
    try {
      const n = await api.call(api.client.POST("/financeiro/condicoes-pagamento/{id}/duplicar", { params: { path: { id: c.id } } }));
      await qc.invalidateQueries({ queryKey: ["condicoes-pagamento"] });
      toast(`Criada "${n.nome}".`);
      nav({ to: "/configuracoes/condicoes-pagamento/$id", params: { id: n.id } });
    } catch (e) {
      toast(msgErro(e, "Não foi possível duplicar."), "erro");
    }
  }

  const vazio = !isPending && !error && (data?.length ?? 0) === 0 && !q;
  return (
    <div className="condicoes-cfg" data-testid="condicoes-pagamento">
      <Head titulo="Condições de pagamento">
        {podeCriar && (
          <Link className="btn primary" to="/configuracoes/condicoes-pagamento/nova" data-testid="nova-condicao">
            <Plus className="ic" />
            Nova condição
          </Link>
        )}
      </Head>
      {!vazio && (
        <div className="cond-busca">
          <ComMicrofone aoTexto={setBusca}>
            <Input value={busca} onChange={(e) => setBusca(e.target.value)} placeholder="Buscar condição" aria-label="Buscar condição" />
          </ComMicrofone>
        </div>
      )}
      {isPending && <Spinner />}
      {error && <div className="note warn">Não foi possível carregar as condições.</div>}
      {vazio && (
        <Empty
          title={'Por enquanto, apenas "parcelas iguais"'}
          text={'Crie condições como 30/60/90 ou "entrada 30 % + 2x" para gerar as parcelas com um clique. Sem condição, mantém-se o parcelamento em parcelas iguais.'}
          action={podeCriar ? (
            <Link className="btn primary" to="/configuracoes/condicoes-pagamento/nova">
              Criar condição
            </Link>
          ) : undefined}
        />
      )}
      {data && data.length > 0 && (
        <div className="table-wrap">
          <table aria-label="Condições de pagamento" className="itab linhas-cartoes">
            <thead>
              <tr>
                <th>Condição</th>
                <th>Prazos</th>
                <th>Percentuais</th>
                <th>Observação</th>
                <ThAcoes />
              </tr>
            </thead>
            <tbody>
              {data.map((c) => (
                <tr key={c.id} data-testid="condicao-linha">
                  <td data-label="Condição">
                    <b>{c.nome}</b>
                  </td>
                  <td data-label="Prazos">{prazosTexto(c)}</td>
                  <td data-label="Percentuais" className="num">
                    {percentuaisTexto(c)}
                  </td>
                  <td data-label="Observação">
                    <span className="cond-selos">
                      {c.padrao && <span className="pill ok">Padrão da empresa</span>}
                      {!c.ativa && <span className="pill">Inativa</span>}
                      {Number(c.desconto_pct) > 0 && <span className="pill">Desconto {numeroAte(Number(c.desconto_pct), 3)} %</span>}
                      {c.usos > 0 && <span className="muted">{contagem(c.usos, "uso", "usos")}</span>}
                    </span>
                  </td>
                  <td data-label="Ações" className="cond-acoes">
                    {podeEditar && (
                      <Link className="btn ghost" to="/configuracoes/condicoes-pagamento/$id" params={{ id: c.id }} aria-label={`Editar ${c.nome}`}>
                        <PencilSimple className="ic" />
                        Editar
                      </Link>
                    )}
                    {podeCriar && (
                      <button className="btn ghost" onClick={() => duplicar(c)} aria-label={`Duplicar ${c.nome}`}>
                        <CopySimple className="ic" />
                        Duplicar
                      </button>
                    )}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
      {data && data.length === 0 && q && <p className="muted">Nenhuma condição com esse nome.</p>}
    </div>
  );
}

type PF = { base: "emissao" | "fim_mes" | "dia_fixo"; dias: string; meses: string; percentual: string; com_desconto: boolean };
const BASES = [
  { value: "emissao", label: "Emissão do documento" },
  { value: "fim_mes", label: "Fim do mês + N dias" },
  { value: "dia_fixo", label: "Dia fixo do mês" },
];

/** Divide 100 % em n partes de 2 casas; a última leva o resto. */
const partesIguais = (n: number) => {
  const base = Math.floor(10000 / n) / 100;
  return Array.from({ length: n }, (_, k) => n2(k === n - 1 ? arred(100 - base * (n - 1)) : base));
};

export function CondicaoEditar({ id }: { id?: string }) {
  const toast = useToast();
  const qc = useQueryClient();
  const celular = useModoUI() === "celular";
  const nav = useNavigate();
  const existente = useQuery({ queryKey: ["condicao-pagamento", id], enabled: !!id, queryFn: () => api.call(api.client.GET("/financeiro/condicoes-pagamento/{id}", { params: { path: { id: id! } } })) });
  const [nome, setNome] = useState("");
  const [ativa, setAtiva] = useState(true);
  const [padrao, setPadrao] = useState(false);
  const [obs, setObs] = useState("");
  const [descOn, setDescOn] = useState(false);
  const [descPct, setDescPct] = useState("5,00");
  const [descDias, setDescDias] = useState("0");
  const [descParcelas, setDescParcelas] = useState<"todas" | "marcadas">("todas");
  const [ajuste, setAjuste] = useState<"manter" | "proximo_dia_util" | "dia_util_anterior">("manter");
  const [parcelas, setParcelas] = useState<PF[]>([{ base: "emissao", dias: "0", meses: "1", percentual: "100,00", com_desconto: false }]);
  const idsParcelas = useLinhasComId();
  const [valor, setValor] = useState("1.000,00");
  const [emissao, setEmissao] = useState(hoje());
  const [erros, setErros] = useState<Record<string, string>>({});
  // UX-22c: o erro das parcelas é a mensagem sob a grade (`small.err`), não um `Field`
  const irParaErro = useIrParaErro(SELETOR_ERRO_COM_MENSAGEM);
  const [salvando, setSalvando] = useState(false);
  const [versao, setVersao] = useState<string>();
  const alterado = useRef(false);
  const [tocou, setTocou] = useState(false); // ROB-56: o `alterado` não re-renderiza; este alimenta o aviso de saída
  const saida = useSaidaSegura(tocou);
  const alterar = <T,>(setter: (valor: T) => void) => (valor: T) => {
    alterado.current = true;
    setTocou(true);
    setter(valor);
  };

  useEffect(() => {
    const d = existente.data;
    if (!d || alterado.current) return;
    setNome(d.nome);
    setAtiva(d.ativa);
    setPadrao(d.padrao);
    setObs(d.observacao);
    setDescOn(Number(d.desconto_pct) > 0);
    setDescPct(Number(d.desconto_pct) > 0 ? n2(d.desconto_pct) : "5,00");
    setDescDias(String(d.desconto_dias));
    setDescParcelas(d.desconto_parcelas as "todas");
    setAjuste(d.ajuste_vencimento);
    setParcelas(d.parcelas.map((p) => ({ base: p.base as PF["base"], dias: String(p.dias), meses: String(p.meses || 1), percentual: n2(p.percentual), com_desconto: p.com_desconto })));
    setVersao(d.atualizado_em);
  }, [existente.data]);

  const soma = arred(parcelas.reduce((s, p) => s + (parseNum(p.percentual) || 0), 0));
  const fecha = Math.abs(soma - 100) < 0.005;
  const corpo = (): Schemas["CondicaoEntrada"] => ({
    nome,
    ativa,
    padrao,
    observacao: obs,
    desconto_pct: descOn ? apiNum(descPct) : "0",
    desconto_dias: descOn ? Math.max(0, Math.floor(parseNum(descDias) || 0)) : 0,
    desconto_parcelas: descParcelas,
    ajuste_vencimento: ajuste,
    parcelas: parcelas.map((p) => ({ base: p.base, dias: Math.max(0, Math.floor(parseNum(p.dias) || 0)), meses: p.base === "dia_fixo" ? Math.max(1, Math.floor(parseNum(p.meses) || 1)) : 0, percentual: apiNum(p.percentual) ?? "0", com_desconto: p.com_desconto })),
  });

  // simulação ao vivo, sem gravar (rascunho)
  const chave = useDebouncedValor(JSON.stringify([parcelas, descOn, descPct, descDias, descParcelas, ajuste, valor, emissao]), 300);
  const sim = useQuery({
    enabled: parseNum(valor) > 0 && dataIsoValida(emissao),
    queryKey: ["condicao-simulacao", chave],
    queryFn: () => api.call(api.client.POST("/financeiro/condicoes-pagamento/simulacao", { body: { condicao: { ...corpo(), nome: nome || "Rascunho" }, valor: apiNum(valor) ?? "0", emissao } })),
    retry: false,
  });

  const up = (k: number, patch: Partial<PF>) => alterar(setParcelas)((l) => l.map((p, j) => (j === k ? { ...p, ...patch } : p)));
  const salvar = async () => {
    if (id && !versao) return;
    setSalvando(true);
    setErros({});
    try {
      const c = id ? await api.call(api.client.PUT("/financeiro/condicoes-pagamento/{id}", { params: { path: { id } }, body: { ...corpo(), versao } })) : await api.call(api.client.POST("/financeiro/condicoes-pagamento", { body: corpo() }));
      qc.setQueryData(["condicao-pagamento", c.id], c);
      await qc.invalidateQueries({ queryKey: ["condicoes-pagamento"] });
      await qc.invalidateQueries({ queryKey: ["condicao-pagamento"] });
      toast(`Condição "${c.nome}" salva.`);
      saida.liberar();
      // no celular, o «Voltar» da lista não reabre o formulário salvo
      nav({ to: "/configuracoes/condicoes-pagamento", replace: celular });
    } catch (e) {
      if (e instanceof ApiError) {
        setErros(errosDeCampos(e));
        const acao = acaoConflitoDeEdicao(e);
        if (acao) toast(e.message, "erro", acao);
        else if (temErrosDeCampo(e)) irParaErro();
      } else setErros({ _: "Não foi possível salvar." });
    } finally {
      setSalvando(false);
    }
  };

  const total = useMemo(() => sim.data?.parcelas.reduce((s, p) => s + parseNum(p.valor), 0) ?? 0, [sim.data]);
  const comDesconto = sim.data?.parcelas.some((x) => x.desconto_pct) ?? false;
  if (id && (existente.isPending || (existente.data && !versao))) return <Spinner />;
  // QUAL-40: só o 404 é «não encontrada»; rede ou 500 mostram o erro com «Tentar de novo»
  if (id && erroDoDetalhe(existente)) return <ErroCarregar q={existente} oque="a condição de pagamento" />;
  if (id && detalheNaoEncontrado(existente)) return <div className="note warn">Condição não encontrada.</div>;
  const temMarcar = descOn && descParcelas === "marcadas";
  return (
    <div className="condicoes-cfg condicoes-editar" data-testid="condicao-editar">
      {saida.node}
      <Head titulo={id ? "Editar condição de pagamento" : "Nova condição de pagamento"}>
        <Link className="btn ghost" to="/configuracoes/condicoes-pagamento">
          Voltar
        </Link>
        <button className="btn primary" onClick={salvar} disabled={salvando} data-testid="salvar-condicao">
          Salvar
        </button>
      </Head>
      {erros._ && <div className="note warn">{erros._}</div>}
      <section className="fsec">
        <header>
          <h2>Dados</h2>
        </header>
        <div className="fgrid g4">
          <Field label="Nome" req span={2} error={erros.nome}>
            <Input value={nome} onChange={(e) => alterar(setNome)(e.target.value)} maxLength={80} aria-label="Nome da condição" data-testid="condicao-nome" />
          </Field>
          <Field label="Situação">
            <Select value={ativa ? "1" : "0"} onChange={(e) => alterar(setAtiva)(e.target.value === "1")} options={[{ value: "1", label: "Ativa" }, { value: "0", label: "Inativa" }]} aria-label="Situação" />
          </Field>
          <Field label="Padrão da empresa" error={erros.padrao}>
            <Switch checked={padrao} onChange={alterar(setPadrao)} label="Padrão da empresa" />
          </Field>
          <Field label="Observação" span={4}>
            <Input value={obs} onChange={(e) => alterar(setObs)(e.target.value)} maxLength={200} aria-label="Observação" />
          </Field>
        </div>
      </section>

      <section className="fsec">
        <header>
          <h2>Parcelas</h2>
          <p>Cada parcela tem prazo e percentual do total; os percentuais devem totalizar 100 %. A diferença de centavos é lançada na última parcela.</p>
        </header>
        <div className="table-wrap">
          <table aria-label="Parcelas" className="itab linhas-cartoes">
            <thead>
              <tr>
                <th>#</th>
                <th>Contado a partir de</th>
                <th>Dias</th>
                <th className="r">Percentual</th>
                {temMarcar && <th>Desconto</th>}
                <ThAcoes rotulo="Remover" />
              </tr>
            </thead>
            <tbody>
              {parcelas.map((p, k) => (
                <tr key={idsParcelas.chave(k)} data-testid="condicao-parcela">
                  <td data-label="Parcela">{k + 1}</td>
                  <td data-label="Contado a partir de">
                    <select className="var-sel" value={p.base} onChange={(e) => up(k, { base: e.target.value as PF["base"], dias: e.target.value === "dia_fixo" ? "10" : "0", meses: "1" })} aria-label={`Base da parcela ${k + 1}`}>
                      {BASES.map((b) => (
                        <option key={b.value} value={b.value}>
                          {b.label}
                        </option>
                      ))}
                    </select>
                  </td>
                  <td data-label={p.base === "dia_fixo" ? "Dia do mês" : "Dias"}>
                    <div className="cond-dias">
                      <input className={`cell num ${erros[`parcelas.${k}.dias`] ? "invalid" : ""}`} aria-invalid={!!erros[`parcelas.${k}.dias`] || undefined} inputMode="numeric" value={p.dias} onChange={(e) => up(k, { dias: e.target.value })} aria-label={p.base === "dia_fixo" ? `Dia do mês da parcela ${k + 1}` : `Dias da parcela ${k + 1}`} />
                      {p.base === "dia_fixo" && (
                        <label className="cond-meses">
                          <input className={`cell num ${erros[`parcelas.${k}.meses`] ? "invalid" : ""}`} aria-invalid={!!erros[`parcelas.${k}.meses`] || undefined} inputMode="numeric" value={p.meses} onChange={(e) => up(k, { meses: e.target.value })} aria-label={`Meses depois da emissão da parcela ${k + 1}`} />
                          <small>{plural(Number(p.meses), "mês", "meses")} depois</small>
                        </label>
                      )}
                    </div>
                    {erros[`parcelas.${k}.dias`] && <small className="err">{erros[`parcelas.${k}.dias`]}</small>}
                    {erros[`parcelas.${k}.meses`] && <small className="err">{erros[`parcelas.${k}.meses`]}</small>}
                  </td>
                  <td className="r" data-label="Percentual">
                    <input className={`cell num ${erros[`parcelas.${k}.percentual`] ? "invalid" : ""}`} aria-invalid={!!erros[`parcelas.${k}.percentual`] || undefined} inputMode="decimal" value={p.percentual} onChange={(e) => up(k, { percentual: e.target.value })} aria-label={`Percentual da parcela ${k + 1}`} />
                    {erros[`parcelas.${k}.percentual`] && <small className="err">{erros[`parcelas.${k}.percentual`]}</small>}
                  </td>
                  {temMarcar && (
                    <td data-label="Desconto">
                      <label className="ck">
                        <input type="checkbox" checked={p.com_desconto} onChange={(e) => up(k, { com_desconto: e.target.checked })} aria-label={`Desconto na parcela ${k + 1}`} /> Com desconto
                      </label>
                    </td>
                  )}
                  <td data-label="Remover">
                    {parcelas.length > 1 && (
                      <button className="icon-btn rm" onClick={() => alterar(setParcelas)(idsParcelas.remover(parcelas, k))} aria-label={`Remover parcela ${k + 1}`}>
                        <Trash className="ic" />
                      </button>
                    )}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
        <div className="cond-soma-linha">
          <button className="btn ghost" type="button" onClick={() => alterar(setParcelas)((l) => [...l, { base: "emissao", dias: String(((parseNum(l.at(-1)?.dias) || 0) + 30) | 0), meses: "1", percentual: "0,00", com_desconto: false }])} disabled={parcelas.length >= 120}>
            <Plus className="ic" />
            Adicionar parcela
          </button>
          <button className="btn ghost" type="button" onClick={() => alterar(setParcelas)((l) => { const ps = partesIguais(l.length); return l.map((p, k) => ({ ...p, percentual: ps[k] })); })} data-testid="partes-iguais">
            Dividir em partes iguais
          </button>
          <span className={`cond-soma ${fecha ? "ok" : "erro"}`} data-testid="condicao-soma" role="status">
            Soma <b className="num">{numeroEntre(soma, 2, 3)} %</b>.{" "}
            {fecha ? "A diferença de centavos é lançada na última parcela." : soma < 100 ? `Faltam ${numeroAte(100 - soma, 2)} % para totalizar 100 %.` : `Excedem 100 % em ${numeroAte(soma - 100, 2)} %.`}
          </span>
        </div>
        {erros.parcelas && <small className="err">{erros.parcelas}</small>}
      </section>

      <section className="fsec">
        <header>
          <h2>Vencimento em fim de semana ou feriado</h2>
          <p>Aplica-se às parcelas geradas por esta condição na venda, na compra e no Financeiro. Os feriados são os nacionais e os do estado da loja.</p>
        </header>
        <div className="fgrid g4">
          <Field label="Se o vencimento cair em fim de semana ou feriado" error={erros.ajuste_vencimento}>
            <Select
              value={ajuste}
              onChange={(e) => alterar(setAjuste)(e.target.value as typeof ajuste)}
              options={[
                { value: "manter", label: "Manter a data" },
                { value: "proximo_dia_util", label: "Adiar para o próximo dia útil" },
                { value: "dia_util_anterior", label: "Antecipar para o dia útil anterior" },
              ]}
              aria-label="Vencimento em fim de semana ou feriado"
              data-testid="ajuste-vencimento"
            />
          </Field>
        </div>
      </section>

      <section className="fsec">
        <header>
          <h2>Desconto por antecipação</h2>
          <p>É sugerido como desconto concedido (ou obtido) na baixa da conta. Válido apenas até o último dia do período, que nunca excede o vencimento; após essa data aplicam-se a multa e os juros de atraso, nunca ambos.</p>
        </header>
        <div className="toggle-row">
          <div>
            <b>Conceder desconto se pagar antes do vencimento</b>
          </div>
          <Switch checked={descOn} onChange={alterar(setDescOn)} label="Conceder desconto por antecipação" />
        </div>
        {descOn && (
          <div className="fgrid g4">
            <Field label="Desconto (%)" error={erros.desconto_pct}>
              <Input inputMode="decimal" value={descPct} onChange={(e) => alterar(setDescPct)(e.target.value)} aria-label="Desconto por antecipação em %" data-testid="desconto-pct" />
            </Field>
            <Field label="Válido até quantos dias antes do vencimento" hint="0 = até o próprio vencimento" error={erros.desconto_dias}>
              <Input inputMode="numeric" value={descDias} onChange={(e) => alterar(setDescDias)(e.target.value)} aria-label="Dias antes do vencimento" />
            </Field>
            <Field label="Vale para" error={erros.desconto_parcelas}>
              <Select value={descParcelas} onChange={(e) => alterar(setDescParcelas)(e.target.value as "todas")} options={[{ value: "todas", label: "Todas as parcelas" }, { value: "marcadas", label: "Somente as selecionadas" }]} aria-label="Parcelas com desconto" />
            </Field>
          </div>
        )}
      </section>

      <section className="fsec" data-testid="condicao-simulacao">
        <header>
          <h2>Simulação</h2>
          <p>Nada é salvo.</p>
        </header>
        <div className="fgrid g4">
          <Field label="Valor">
            <Input inputMode="decimal" value={valor} onChange={(e) => setValor(e.target.value)} aria-label="Valor da simulação" />
          </Field>
          <Field label="Emissão">
            <Input type="date" value={emissao} onChange={(e) => setEmissao(e.target.value)} aria-label="Emissão da simulação" />
          </Field>
        </div>
        {/* 422 = rascunho incompleto enquanto digita: segue calado como antes; só a falha de verdade avisa */}
        {sim.isError && !ehStatus(sim.error, 422) && <div className="note warn" role="alert">{msgErroLeitura(sim.error, "Não foi possível simular.")}</div>}
        {sim.data && !sim.data.valida && <div className="note warn">{sim.data.mensagem}</div>}
        {sim.data?.valida && (
          <>
            <div className="table-wrap">
              <table aria-label="Simulação" className="itab linhas-cartoes">
                <thead>
                  <tr>
                    <th>Parcela</th>
                    <th>Vencimento</th>
                    <th className="r">%</th>
                    <th className="r">Valor</th>
                    {comDesconto && <th>Desconto por antecipação</th>}
                  </tr>
                </thead>
                <tbody>
                  {sim.data.parcelas.map((p) => (
                    <tr key={p.numero} data-testid="simulacao-parcela">
                      <td data-label="Parcela">{p.numero}</td>
                      <td data-label="Vencimento">
                        {dataBRd(p.vencimento)}
                        {p.movido_de && (
                          <small className="muted" data-testid="simulacao-movido">
                            {" "}
                            movido de {dataBRd(p.movido_de).slice(0, 5)} ({NOMES_DIA_SEMANA[new Date(`${p.movido_de}T12:00:00`).getDay()]})
                          </small>
                        )}
                      </td>
                      <td className="r" data-label="%">
                        {numeroAte(Number(p.percentual), 3)} %
                      </td>
                      <td className="r num" data-label="Valor">
                        {brl(p.valor)}
                      </td>
                      {comDesconto && (
                        <td data-label="Desconto por antecipação" className="muted">
                          {descontoTexto(p.desconto_pct, p.desconto_ate)}
                        </td>
                      )}
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
            <p className="muted" data-testid="simulacao-total">
              Total <b className="num">{brl(total)}</b>. {sim.data.conferido ? "Conferido em centavos; a diferença, se houver, é lançada na última parcela." : "A soma não corresponde ao total."}
            </p>
          </>
        )}
      </section>
    </div>
  );
}

