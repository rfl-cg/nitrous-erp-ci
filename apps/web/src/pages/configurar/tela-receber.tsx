import type { Schemas } from "@nitrous/api-client";
import { Check, Info, Money } from "@phosphor-icons/react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { lazy, Suspense, useEffect, useRef, useState } from "react";
import { msgErroLocal } from "../../lib/erro";
import { api, useCan } from "../../lib/session";
import { ErroCarregar, estadoDaLista } from "../../ui/ErroCarregar";
import { Button, Spinner, useConfirm, useToast } from "../../ui/ui";
import { contaNova, contaParaEdicao, formaParaEdicao } from "../financeiro/edicao";
import { ConectarNaCentral } from "../integracoes/ConectarNaCentral";
import { Corpo, Rodape, semPermissao, Seta, TelaSemPermissao, useTelaSuja, type Ctx } from "./comum";
import "./telas-dia.css";

// ONB-02 · tela 7 «Como você recebe»: formas de pagamento, conta que recebe e ligação com o banco e o Mercado Pago.
// Só compõe o financeiro. O ramo sugere; nada é trocado sem a pessoa tocar em «Continuar», e uma empresa que já mexeu nas
// formas vê o que está ativo, sem marcação nova.
const BancoApiSecao = lazy(() => import("../financeiro/BancoApiSecao").then((m) => ({ default: m.BancoApiSecao })));
const MercadoPagoConfig = lazy(() => import("../integracoes/MercadoPagoConfig").then((m) => ({ default: m.MercadoPagoConfig })));

const RAMO: Record<string, string> = { varejo: "no varejo", atacado: "no atacado", externas: "nas vendas externas", ecommerce: "no e-commerce", servicos: "em serviços" };
const BANCOS = [{ id: "inter", nome: "Banco Inter", curto: "Inter" }, { id: "itau", nome: "Itaú", curto: "Itaú" }, { id: "c6", nome: "C6 Bank", curto: "C6" }] as const;

type Forma = Schemas["FinFormaPagamento"];
type Conta = Schemas["ContaBancaria"];
const dadosDaConta = (c?: Conta) => ({ banco: c?.banco ?? "", agencia: c?.agencia ?? "", conta: c?.conta ?? "" });

export function TelaReceber({ ctx }: { ctx: Ctx }) {
  if (semPermissao(ctx.status, "receber")) return <TelaSemPermissao ctx={ctx} id="receber" icone={<Money className="ic" />} titulo="Formas de recebimento" />;
  return <Receber ctx={ctx} />;
}

function Receber({ ctx }: { ctx: Ctx }) {
  const can = useCan();
  const qc = useQueryClient();
  const toast = useToast();
  const formas = useQuery({ queryKey: ["fin-formas"], queryFn: () => api.call(api.client.GET("/financeiro/formas-pagamento")) });
  const contas = useQuery({ queryKey: ["fin-contas"], queryFn: () => api.call(api.client.GET("/financeiro/contas-bancarias", { params: { query: {} } })) });
  const { segmentos, sugestoes } = ctx.status;
  const [marcadas, setMarcadas] = useState<Record<string, boolean> | null>(null);
  const [dados, setDados] = useState<{ banco: string; agencia: string; conta: string } | null>(null);
  const [banco, setBanco] = useState<(typeof BANCOS)[number] | null>(null);
  const [salvando, setSalvando] = useState(false);
  const iniciou = useRef(false);

  // vale-compra é do sistema: fica como está
  const sugerida = (f: Forma) => (f.tipo === "vale" ? f.ativo : sugestoes.formas.includes(f.tipo));
  const sugerindo = sugestoes.formas_padrao && sugestoes.formas.length > 0;
  // qual conta os campos gravam: a que já tem banco; sem nenhuma, uma nova (nunca o «Caixa» sem a pessoa escolher). "" = nova
  const [escolhida, setEscolhida] = useState<string | null>(null);
  const ativas = contas.data?.items.filter((c) => c.ativo) ?? [];
  const podeCriar = can("financeiro.auxiliares.criar");
  const contaId = escolhida ?? ativas.find((c) => c.banco)?.id ?? (podeCriar ? "" : ativas[0]?.id ?? "");
  const conta: Conta | undefined = ativas.find((c) => c.id === contaId);
  const { confirm, node: confirmacao } = useConfirm();

  useEffect(() => {
    if (iniciou.current || !formas.data || !contas.data) return;
    iniciou.current = true;
    setMarcadas(Object.fromEntries(formas.data.map((f) => [f.id, sugerindo ? sugerida(f) : f.ativo])));
    setDados(dadosDaConta(conta));
    // eslint-disable-next-line react-hooks/exhaustive-deps -- marca uma vez, quando as duas listas chegam; depois manda o que a pessoa tocou
  }, [formas.data, contas.data]);

  const falha = estadoDaLista(formas, false) === "erro" ? formas : estadoDaLista(contas, false) === "erro" ? contas : null;
  const mudancas = marcadas ? (formas.data ?? []).filter((f) => !!marcadas[f.id] !== f.ativo) : [];
  const ativar = mudancas.filter((f) => !f.ativo).map((f) => f.nome);
  const desativar = mudancas.filter((f) => f.ativo).map((f) => f.nome);
  const difere = (c?: Conta, d = dados) => !!d && (d.banco !== dadosDaConta(c).banco || d.agencia !== dadosDaConta(c).agencia || d.conta !== dadosDaConta(c).conta);
  const mudouConta = difere(conta);
  useTelaSuja(ctx, mudouConta);
  const podeConta = conta ? can("financeiro.auxiliares.editar") : podeCriar;
  // o que a pessoa já digitou vai junto para a conta escolhida; sem digitação, os campos mostram os dela
  const escolher = (id: string) => {
    if (!mudouConta) setDados(dadosDaConta(ativas.find((c) => c.id === id)));
    setEscolhida(id);
    setBanco(null);
  };

  // acao-sem-aviso:ok quem chama (salvar e ligar, abaixo) trata a recusa e avisa com toast
  const salvarConta = async (d = dados) => {
    if (!d || !difere(conta, d) || !podeConta) return;
    if (conta) {
      const { id, ...body } = contaParaEdicao(conta); // o id vai no endereço: no corpo o servidor recusa
      await api.call(api.client.PUT("/financeiro/contas-bancarias/{id}", { params: { path: { id } }, body: { ...body, ...d } }));
      await qc.invalidateQueries({ queryKey: ["fin-contas"] });
    } else {
      const nova = await api.call(api.client.POST("/financeiro/contas-bancarias", { body: { ...contaNova(), ...d, nome: d.banco.trim() || "Conta bancária" } }));
      await qc.invalidateQueries({ queryKey: ["fin-contas"] });
      setEscolhida(nova.id);
    }
  };
  const salvar = async () => {
    if (desativar.length && !(await confirm("Desativar formas de pagamento?", `Ao continuar, deixam de ser oferecidas nas vendas e no financeiro: ${desativar.join(", ")}.`, "Desativar", true))) return false;
    setSalvando(true);
    try {
      for (const f of mudancas) {
        const { id, ...body } = formaParaEdicao(f);
        await api.call(api.client.PUT("/financeiro/formas-pagamento/{id}", { params: { path: { id } }, body: { ...body, ativo: !f.ativo } }));
      }
      await salvarConta();
      await qc.invalidateQueries({ queryKey: ["fin-formas"] });
      void qc.invalidateQueries({ queryKey: ["formas-pagamento"] });
      return true;
    } catch (e) {
      // o que já foi gravado vale: a tela relê para mostrar o estado de verdade
      await qc.invalidateQueries({ queryKey: ["fin-formas"] });
      toast(msgErroLocal(e, "Não foi possível salvar. Tente novamente."), "erro");
      return false;
    } finally {
      setSalvando(false);
    }
  };
  const ligar = async (b: (typeof BANCOS)[number]) => {
    if (!dados) return;
    // a ligação é da conta gravada: grava o banco escolhido antes de abrir
    try {
      // conta nova sem nada digitado: o banco tocado é o dela
      const d = !conta && !mudouConta ? { ...dados, banco: b.nome } : dados;
      if (!conta || mudouConta) {
        setDados(d);
        await salvarConta(d);
      }
      setBanco(b);
    } catch (e) {
      toast(msgErroLocal(e, "Não foi possível salvar a conta."), "erro");
    }
  };

  const ramos = segmentos.map((s) => RAMO[s]).filter(Boolean).join(" e ");
  return (
    <section className="cfg-scr" data-s="receber">
      <Corpo icone={<Money className="ic" />} titulo="Formas de recebimento"
        lead={sugerindo ? `As formas mais usadas ${ramos} já estão marcadas. Toque para marcar ou desmarcar.` : "Estas são as formas de pagamento da empresa. Toque para marcar ou desmarcar."}>
        {falha && <ErroCarregar q={falha} oque="as formas de pagamento" />}
        {!falha && !marcadas && <Spinner />}
        {marcadas && dados && (
          <>
            <div className="cfg-pays" role="group" aria-label="Formas de pagamento" data-testid="cfg-formas">
              {(formas.data ?? []).map((f) => (
                <button key={f.id} type="button" role="checkbox" className="cfg-pay" aria-checked={!!marcadas[f.id]} data-tipo={f.tipo} onClick={() => setMarcadas({ ...marcadas, [f.id]: !marcadas[f.id] })}>
                  <span className="ock"><Check className="ic" weight="bold" /></span>{f.nome}
                </button>
              ))}
            </div>
            {!sugerindo && sugestoes.formas.length > 0 && (
              <button type="button" className="btn sm cfg-sugerir" onClick={() => setMarcadas(Object.fromEntries((formas.data ?? []).map((f) => [f.id, sugerida(f)])))} data-testid="cfg-sugeridas">Marcar as sugeridas para o ramo</button>
            )}
            <p className="cfg-hint" aria-live="polite" data-testid="cfg-mudancas">
              {mudancas.length > 0 && <>Ao continuar: {ativar.length > 0 && `ativa ${ativar.join(", ")}`}{ativar.length > 0 && desativar.length > 0 && "; "}{desativar.length > 0 && `desativa ${desativar.join(", ")}`}.</>}
            </p>
            {segmentos.some((s) => s === "externas" || s === "ecommerce") && <p className="cfg-hint">Para link de pagamento, conecte o Mercado Pago abaixo.</p>}

            <h2 className="cfg-sub">Conta que recebe <small>onde são recebidos Pix e boletos</small></h2>
            {ativas.length > 0 && (
              <label className="cfg-fld cfg-conta-escolha">
                <span>Salvar na conta</span>
                <select className="cfg-in" value={contaId} onChange={(e) => escolher(e.target.value)} data-testid="cfg-conta-escolha">
                  {ativas.map((c) => <option key={c.id} value={c.id}>{c.nome}</option>)}
                  {podeCriar && <option value="">Criar uma conta nova</option>}
                </select>
              </label>
            )}
            <div className="cfg-row3">
              <label className="cfg-fld"><span>Banco</span><input className="cfg-in" value={dados.banco} disabled={!podeConta} placeholder="Ex.: 077 · Banco Inter" onChange={(e) => setDados({ ...dados, banco: e.target.value })} data-testid="cfg-conta-banco" /></label>
              <label className="cfg-fld"><span>Agência</span><input className="cfg-in num" inputMode="numeric" value={dados.agencia} disabled={!podeConta} onChange={(e) => setDados({ ...dados, agencia: e.target.value })} data-testid="cfg-conta-agencia" /></label>
              <label className="cfg-fld"><span>Conta (com dígito)</span><input className="cfg-in num" value={dados.conta} disabled={!podeConta} onChange={(e) => setDados({ ...dados, conta: e.target.value })} data-testid="cfg-conta-numero" /></label>
            </div>

            <h2 className="cfg-sub">Conectar ao banco <small>baixa automática dos pagamentos</small></h2>
            <ul className="cfg-stl" data-testid="cfg-bancos">
              {can("financeiro.bancos.api.configurar|financeiro.bancos.api.ver") && BANCOS.map((b) => (
                <li key={b.id}>
                  <span className="stt"><b>{b.curto}</b><small>Pix, boleto e extrato</small></span>
                  <button type="button" className="btn sm" aria-label={`Conectar ${b.nome}`} aria-expanded={banco?.id === b.id} onClick={() => void ligar(b)} data-testid={`cfg-banco-${b.id}`}>Conectar</button>
                </li>
              ))}
              <li>
                <span className="stt"><b>Mercado Pago</b><small>Link de pagamento e maquininha</small></span>
                <ConectarNaCentral app="mp" nome="Mercado Pago" testid="cfg-banco-mp" />
              </li>
            </ul>
            {banco && conta && <div className="cfg-bloco" data-testid="cfg-banco-conexao"><Suspense fallback={<Spinner />}><BancoApiSecao key={banco.id} contaId={conta.id} bancoNome={banco.nome} /></Suspense></div>}
            {can("integracoes.configurar") && <Suspense fallback={null}><MercadoPagoConfig /></Suspense>}
            {!podeConta && <p className="cfg-note"><Info className="ic" /><span>Solicite ao administrador o cadastro da conta.</span></p>}
          </>
        )}
      </Corpo>
      <Rodape ctx={ctx}>
        <span className="grow" />
        <Button type="button" className="primary xl" carregando={ctx.ocupado || salvando} disabled={!marcadas} onClick={() => void ctx.continuar(salvar)} data-testid="cfg-continuar">Continuar<Seta /></Button>
      </Rodape>
      {confirmacao}
    </section>
  );
}
