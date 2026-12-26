import { casa, reduzMovimento } from "../../lib/midia";
import { msgErroLocal, MSG_CONFIRA_CAMPOS, temErrosDeCampo, ehSemPermissao } from "../../lib/erro";
import { ApiError } from "@nitrous/api-client";
import { Briefcase, Buildings, Check, Clock, DotsThree, Globe, HandWaving, Info, MagnifyingGlass, MapPin, Moon, Palette, Plus, Storefront, Sun, Tag, Truck, UploadSimple } from "@phosphor-icons/react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useEffect, useRef, useState } from "react";
import { BLOCO_ENDERECO } from "../../lib/auto-consulta";
import { useEscritor } from "../../lib/useEscritor";
import { useCepAuto } from "../../lib/consulta-cep";
import { comCodigoDaCidade, msgFalhaCEP } from "../../lib/consulta-cep-mapa";
import { gravarDadosLoja, useCnpjAuto, type DadosEmpresa } from "../../lib/consulta-cnpj";
import { dadosDaReceita, enderecoEmLinha, mensagemErroCNPJ, normalizarReceita, type EmpresaReceita } from "../../lib/consulta-cnpj-mapa";
import { limparCNPJ, maskCEP, maskCNPJ, maskPhone, validarCNPJ } from "../../lib/format";
import { recortarLogo, type ProporcaoLogo } from "../../lib/logo";
import { aplicarPrefs, lerPrefs } from "../../lib/prefs-aparelho";
import { api } from "../../lib/session";
import { Button, Field, Input, Select, Spinner, useToast } from "../../ui/ui";
import { CartaoEmpresa } from "../../ui/CartaoEmpresa";
import { NovaLoja, useDescarteDaLista } from "../../ui/NovaLoja";
import { AvisoAtualizar, ErroCarregar, ErroOpcoes, estadoDaLista } from "../../ui/ErroCarregar";
import { UFS } from "../../lib/uf";
import { Corpo, primeiroNome, Rodape, Seta, useTelaSuja, type Ctx } from "./comum";
import { ONB_KEY } from "./useOnboarding";
import { useIrParaErro } from "../../lib/ir-para-erro";


/* ---------- 1 · Olá ---------- */
export function TelaOla({ ctx }: { ctx: Ctx }) {
  const primeiro = primeiroNome(ctx.me.nome);
  return (
    <section className="cfg-scr" data-s="ola">
      <Corpo icone={<HandWaving className="ic" />} titulo={`Olá, ${primeiro}. Vamos deixar o Nitrous com a cara da sua empresa.`}
        lead="Uma pergunta por vez. Tudo fica salvo a cada passo: você pode parar e continuar depois, de qualquer aparelho.">
        <span className="cfg-time"><Clock className="ic" />Leva uns 5 minutos. Dá para pular tudo.</span>
        <div className="cfg-hello">
          <div><Buildings className="ic" /><b>Sua empresa</b>CNPJ, ramo, lojas e marca.</div>
          <div><Tag className="ic" /><b>Seu dia a dia</b>Dados, recebimentos e notas.</div>
          <div><Check className="ic" /><b>Equipe e segurança</b>Convites, conexões e o app.</div>
        </div>
      </Corpo>
      <Rodape ctx={ctx}>
        <button type="button" className="btn ghost xl" onClick={() => void ctx.sair("pular")} data-testid="cfg-pular-tudo">Pular tudo e ir para o Início</button>
        <span className="grow" />
        <Button type="button" className="primary xl" carregando={ctx.ocupado} onClick={() => void ctx.continuar()} data-testid="cfg-continuar">Começar<Seta /></Button>
      </Rodape>
    </section>
  );
}

/** Os dados da empresa que vêm do CNPJ: o que volta quando o mesmo número volta (o contato é da pessoa). */
const daEmpresa = ({ razao_social, fantasia, cnae, cep, logradouro, numero, complemento, bairro, cidade, uf, codigo_municipio }: DadosEmpresa) => ({ razao_social, fantasia, cnae, cep, logradouro, numero, complemento, bairro, cidade, uf, codigo_municipio });

/* ---------- 2 · Empresa pelo CNPJ ---------- */
const REGIME: Record<number, string> = { 1: "Simples Nacional", 2: "Simples Nacional (excesso de sublimite)", 3: "Regime normal (Lucro presumido ou real)" };
const cnae = (s: string) => (/^\d{7}$/.test(s) ? `${s.slice(0, 4)}-${s[4]}/${s.slice(5)}` : s);

export function TelaCnpj({ ctx }: { ctx: Ctx }) {
  const { me, loja } = ctx;
  const qc = useQueryClient();
  const toast = useToast();
  const dados = useQuery({ queryKey: ["empresa", loja], queryFn: () => api.call(api.client.GET("/lojas/{id}/empresa", { params: { path: { id: loja } } })) });
  const [d, setD] = useState<DadosEmpresa | null>(null);
  const [fase, setFase] = useState<"digitar" | "achou" | "manual">("digitar");
  const [rev, setRev] = useState(0);
  const [aviso, setAviso] = useState("");
  const [erros, setErros] = useState<Record<string, string>>({});
  // o nome da empresa (o dos e-mails)
  const [empresa, setEmpresa] = useState(me.empresa);
  // UX-22c: o CNPJ grande marca o erro com `aria-invalid`, não com o `Field`
  const irParaErro = useIrParaErro('.has-error, input[aria-invalid="true"]');
  const iniciou = useRef(false);
  const timers = useRef<number[]>([]);
  useEffect(() => () => timers.current.forEach(clearTimeout), []);
  // o último valor dos dados: a consulta responde depois de outras digitações
  const dRef = useRef(d);
  dRef.current = d;
  // o que a consulta (ou o que já veio gravado) pôs: só isso, e o que está vazio, é trocado ou desfeito
  const escritor = useEscritor<DadosEmpresa>(dRef, (m) => setD((x) => (x ? { ...x, ...m } : x)));

  const aplicar = (novo: Partial<DadosEmpresa>, peloCEP = false) => {
    const atual = dRef.current;
    if (!atual) return;
    // cidade trocada: o código do IBGE antigo não vale mais
    const completar = (m: Record<string, unknown>) => comCodigoDaCidade(atual, m as Partial<DadosEmpresa>) as Record<string, unknown>;
    if (peloCEP) escritor.preencherCEP(novo, completar);
    else escritor.preencher(novo as Record<string, unknown>, [BLOCO_ENDERECO], completar);
  };
  const achou = (r: EmpresaReceita) => {
    const { alerta, situacao } = normalizarReceita(r);
    setErros({});
    setAviso(alerta ? `CNPJ com situação ${situacao}. Confira antes de seguir.` : "");
    aplicar(dadosDaReceita(r));
    setFase("achou");
    revelar();
  };
  /** O que estava na tela quando o CNPJ gravado saiu do campo: se o mesmo número voltar, volta isto, e não o que a Receita diz. */
  const doGravado = useRef<Record<string, unknown> | null>(null);
  const cnpjGravado = limparCNPJ(dados.data?.cnpj ?? "");
  const consulta = useCnpjAuto({
    aoAchar: achou,
    aoFalhar: (erro) => {
      // sem a permissão de consulta, a pessoa só digita à mão
      if (!ehSemPermissao(erro)) setAviso(mensagemErroCNPJ(erro));
      setFase("manual");
    },
    aoSair: (_, de) => {
      if (de === cnpjGravado && dRef.current) doGravado.current = daEmpresa(dRef.current);
      setAviso("");
      escritor.desfazer("documento");
    },
  });
  const cep = useCepAuto({
    aoAchar: (r, lido) => {
      if (limparCNPJ(dRef.current?.cep ?? "") !== lido) return;
      setErros(({ cep: _cep, ...resto }) => resto);
      aplicar(r, true);
    },
    aoFalhar: (erro, lido) => {
      if (limparCNPJ(dRef.current?.cep ?? "") === lido) escritor.cepFalhou(lido);
      if (!ehSemPermissao(erro)) setErros((x) => ({ ...x, cep: msgFalhaCEP(erro) }));
    },
    aoSair: () => escritor.desfazer("cep"),
  });

  useEffect(() => {
    if (iniciou.current || !dados.data) return;
    iniciou.current = true;
    setD(dados.data);
    // a loja já tem CNPJ e razão social (voltou a esta tela, ou veio de outro lugar): só confere
    if (limparCNPJ(dados.data.cnpj).length === 14 && dados.data.razao_social) {
      // o gravado conta como vindo de uma consulta: outro CNPJ troca os dados dele (contato e código da cidade ficam)
      const { codigo_municipio: _, ...gravados } = daEmpresa(dados.data);
      escritor.assumir(gravados);
      consulta.assumir(dados.data.cnpj);
      setFase("achou");
      setRev(5);
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps -- só na primeira leitura; o gancho e o escritor são sempre os mesmos
  }, [dados.data]);
  useTelaSuja(ctx, empresa !== me.empresa || (!!d && !!dados.data && JSON.stringify(d) !== JSON.stringify(dados.data)));

  const revelar = () => {
    timers.current.forEach(clearTimeout);
    if (reduzMovimento()) return setRev(5);
    setRev(0);
    timers.current = [1, 2, 3, 4, 5].map((i) => window.setTimeout(() => setRev(i), 120 + i * 90));
  };
  const set = (k: keyof DadosEmpresa, v: string) => setD((x) => (x ? { ...x, [k]: v } : x));
  const erroDe = (k: string) => erros[k];

  // «Buscar»: repete a consulta (a automática já saiu quando o CNPJ ficou completo)
  const buscar = () => {
    if (!d) return;
    setAviso("");
    setErros({});
    consulta.consultar(d.cnpj);
  };

  const salvar = async () => {
    if (!d) return false;
    setErros({});
    const num = limparCNPJ(d.cnpj);
    if (num && !validarCNPJ(d.cnpj)) {
      setErros({ cnpj: "CNPJ inválido. Confira os dígitos." });
      irParaErro();
      return false;
    }
    const nomeEmpresa = empresa.trim();
    if (nomeEmpresa.length < 2) {
      setErros({ nome: "Informe o nome da empresa." });
      irParaErro();
      return false;
    }
    try {
      if (nomeEmpresa !== me.empresa) await api.call(api.client.PUT("/primeiro-acesso/empresa", { body: { nome: nomeEmpresa } }));
      const r = await gravarDadosLoja(loja, { cnpj: num, razao_social: d.razao_social, fantasia: d.fantasia, cnae: d.cnae, crt: d.crt, email: d.email, telefone: d.telefone, cep: d.cep, logradouro: d.logradouro, numero: d.numero, complemento: d.complemento, bairro: d.bairro, cidade: d.cidade, uf: d.uf, codigo_municipio: d.codigo_municipio });
      qc.setQueryData(["empresa", loja], r);
      setD(r); // o que o servidor gravou: nada mais a descartar
      // a loja principal ainda leva o nome digitado no cadastro: passa a ser o nome fantasia (a pessoa ajusta na tela de lojas)
      if (me.loja_atual.nome === me.empresa && d.fantasia.trim().length >= 2 && d.fantasia.trim() !== me.loja_atual.nome) {
        await api.call(api.client.PUT("/lojas/{id}", { params: { path: { id: loja } }, body: { nome: d.fantasia.trim() } }));
      }
      await qc.invalidateQueries({ queryKey: ["me"] });
      void qc.invalidateQueries({ queryKey: ["lojas-gestao"] });
      return true;
    } catch (e) {
      if (e instanceof ApiError && temErrosDeCampo(e)) {
        setErros(e.fields);
        setFase("manual");
        irParaErro();
        toast(MSG_CONFIRA_CAMPOS, "erro");
      } else toast(msgErroLocal(e, "Não foi possível salvar a empresa. Tente de novo."), "erro");
      return false;
    }
  };

  // a leitura falhou (TD-ERRO-LISTAS-e): o erro com «Tentar de novo» fica neste passo, sem levar a pessoa a outro (antes girava para sempre)
  if (!d) return <section className="cfg-scr" data-s="cnpj"><Corpo icone={<Buildings className="ic" />} titulo="Qual é o CNPJ da empresa?">{estadoDaLista(dados, false) === "erro" ? <ErroCarregar q={dados} oque="os dados da empresa" /> : <Spinner />}</Corpo></section>;
  const buscando = consulta.estado(d.cnpj).fase === "buscando";
  const linhas: [string, string][] = [["Razão social", d.razao_social], ["Nome fantasia", d.fantasia], ["Endereço", enderecoEmLinha(d)], ["Regime", REGIME[d.crt] ?? ""], ["Atividade", cnae(d.cnae)]];
  return (
    <section className="cfg-scr" data-s="cnpj">
      <Corpo icone={<Buildings className="ic" />} titulo="Qual é o CNPJ da empresa?" lead="Buscamos na Receita a razão social, o endereço e o regime. Você só confere.">
        <div className="cfg-cnpj">
          <label className="sr" htmlFor="cfg-cnpj">CNPJ</label>
          <input id="cfg-cnpj" className="cfg-in big" inputMode="text" autoCapitalize="characters" autoComplete="off" placeholder="00.000.000/0000-00" value={maskCNPJ(d.cnpj)} data-testid="cfg-cnpj" aria-invalid={!!erroDe("cnpj")}
            onChange={(e) => {
              const v = limparCNPJ(e.target.value);
              set("cnpj", v);
              setAviso("");
              // o CNPJ gravado voltou depois de apagado ou trocado: voltam os dados que estavam na tela, sem consultar
              if (v === cnpjGravado && doGravado.current) {
                consulta.assumir(v);
                escritor.desfazer("documento");
                escritor.retomar(doGravado.current, [BLOCO_ENDERECO]);
                doGravado.current = null;
                setFase("achou");
                setRev(5);
                return;
              }
              // apagou o fim e redigitou o mesmo número: os dados continuam aqui, é só conferir
              const gravado = dados.data && v === limparCNPJ(dados.data.cnpj) && !!d.razao_social && d.razao_social === dados.data.razao_social;
              if (gravado) setFase("achou");
              else if (fase === "achou") setFase("digitar");
              // o CNPJ de antes voltou inteiro: a resposta guardada reaparece sem consultar de novo
              consulta.digitou(v);
            }}
            onKeyDown={(e) => { if (e.key === "Enter" && fase !== "achou" && validarCNPJ(d.cnpj)) buscar(); }} />
          <Button type="button" onClick={buscar} disabled={buscando || !validarCNPJ(d.cnpj)} data-testid="cfg-buscar-cnpj"><MagnifyingGlass className="ic" />Buscar</Button>
        </div>
        {erroDe("cnpj") ? <p className="cfg-err" role="alert">{erroDe("cnpj")}</p> : <p className="cfg-hint" style={{ marginTop: 8 }}>Aceita o CNPJ alfanumérico (a partir de jul/2026).</p>}
        {aviso && <p className="cfg-aviso" role="status" data-testid="cfg-aviso-cnpj"><Info className="ic" />{aviso}</p>}
        <div className="fgrid g4" style={{ marginTop: 14 }}>
          <Field label="Nome da empresa" span={4} error={erroDe("nome")} hint="Aparece no sistema e nos e-mails.">
            <Input value={empresa} onChange={(e) => setEmpresa(e.target.value)} data-testid="cfg-empresa" autoComplete="organization" />
          </Field>
        </div>

        {(buscando || fase === "achou") && (
          <CartaoEmpresa
            testid="cfg-auto"
            buscando={buscando}
            visiveis={rev}
            linhas={linhas}
            cabecalho={buscando ? <><span className="cfg-spin" style={{ color: "var(--accent)" }} /><span>Buscando na Receita…</span></> : <><span>Encontramos a empresa. Confira os dados.</span><span className="cfg-tag ok"><Check className="ic" weight="bold" />{rev >= 5 ? "Conferir" : "Preenchendo"}</span></>}
          />
        )}

        {fase === "manual" && (
          <div className="fgrid g4" style={{ marginTop: 18 }} data-testid="cfg-manual">
            <Field label="Razão social" span={4} error={erroDe("razao_social")}><Input value={d.razao_social} onChange={(e) => set("razao_social", e.target.value)} data-testid="cfg-razao" /></Field>
            <Field label="Nome fantasia" span={2} error={erroDe("fantasia")}><Input value={d.fantasia} onChange={(e) => set("fantasia", e.target.value)} data-testid="cfg-fantasia" /></Field>
            <Field label="Regime" span={2} error={erroDe("crt")}>
              <Select value={String(d.crt)} options={[1, 2, 3].map((n) => ({ value: String(n), label: REGIME[n] }))} onChange={(e) => setD({ ...d, crt: Number(e.target.value) as 1 | 2 | 3 })} />
            </Field>
            <Field label="CEP" span={2} error={erroDe("cep")}>
              <Input value={maskCEP(d.cep)} inputMode="numeric"
                onChange={(e) => { set("cep", e.target.value); setErros(({ cep: _cep, ...resto }) => resto); cep.digitou(e.target.value); }}
                onBlur={() => { if (!d.logradouro) cep.digitou(d.cep); }} />
            </Field>
            <Field label="Logradouro" span={2} error={erroDe("logradouro")}><Input value={d.logradouro} onChange={(e) => set("logradouro", e.target.value)} /></Field>
            <Field label="Número" error={erroDe("numero")}><Input value={d.numero} onChange={(e) => set("numero", e.target.value)} /></Field>
            <Field label="Complemento" error={erroDe("complemento")}><Input value={d.complemento} onChange={(e) => set("complemento", e.target.value)} /></Field>
            <Field label="Bairro" error={erroDe("bairro")}><Input value={d.bairro} onChange={(e) => set("bairro", e.target.value)} /></Field>
            <Field label="Telefone" span={2} error={erroDe("telefone")}><Input value={maskPhone(d.telefone)} inputMode="tel" onChange={(e) => set("telefone", e.target.value)} data-testid="cfg-telefone" /></Field>
            <Field label="E-mail da loja" span={2} error={erroDe("email")}><Input kind="email" type="email" value={d.email} onChange={(e) => set("email", e.target.value)} /></Field>
            <Field label="Cidade" error={erroDe("cidade")}><Input value={d.cidade} onChange={(e) => set("cidade", e.target.value)} /></Field>
            <Field label="UF" error={erroDe("uf") ?? erroDe("codigo_municipio")}>
              <Select value={d.uf} placeholder="UF" options={UFS.map((u) => ({ value: u, label: u }))} onChange={(e) => set("uf", e.target.value)} />
            </Field>
            <Field label="Atividade (CNAE)" span={2} error={erroDe("cnae")}><Input value={d.cnae} onChange={(e) => set("cnae", e.target.value)} /></Field>
          </div>
        )}
      </Corpo>
      <Rodape ctx={ctx}>
        <span className="grow" />
        {fase === "digitar" && <button type="button" className="btn ghost xl" onClick={() => setFase("manual")} data-testid="cfg-a-mao">Preencher à mão</button>}
        {fase === "achou" && <button type="button" className="btn ghost xl" onClick={() => setFase("manual")} data-testid="cfg-corrigir">Corrigir algo</button>}
        {fase === "digitar"
          ? <Button type="button" className="primary xl" carregando={buscando} disabled={!validarCNPJ(d.cnpj)} onClick={buscar} data-testid="cfg-continuar">Buscar e continuar<Seta /></Button>
          : <Button type="button" className="primary xl" carregando={ctx.ocupado} onClick={() => void ctx.continuar(salvar)} data-testid="cfg-continuar">{fase === "achou" ? "Está certo" : "Continuar"}<Seta /></Button>}
      </Rodape>
    </section>
  );
}

/* ---------- 3 · Segmento (ramo de venda) ---------- */
const SEGMENTOS = [
  { id: "varejo", nome: "Varejo", texto: "Loja física, balcão e vitrine", icone: <Storefront className="ic" />, itens: ["Painel de vendas do dia", "Estoque mínimo", "Promoções e etiquetas"] },
  { id: "atacado", nome: "Atacado ou distribuidora", texto: "Venda a prazo para outras empresas", icone: <Truck className="ic" />, itens: ["Tabelas de preço e prazos", "Entregas e romaneio", "Boletos em lote"] },
  { id: "externas", nome: "Vendas externas", texto: "Vendedores na rua, com rota e app", icone: <MapPin className="ic" />, itens: ["Vendas em campo (app)", "Rotas", "Prospecção"] },
  { id: "ecommerce", nome: "E-commerce e marketplaces", texto: "Loja virtual, Mercado Livre, Shopee", icone: <Globe className="ic" />, itens: ["Canais de venda e anúncios", "Expedição", "NF-e dos pedidos online"] },
  { id: "servicos", nome: "Serviços", texto: "Prestação de serviço com NFS-e", icone: <Briefcase className="ic" />, itens: ["NFS-e nacional", "Agenda", "Cobrança recorrente"] },
] as const;

export function TelaSegmento({ ctx }: { ctx: Ctx }) {
  const qc = useQueryClient();
  const toast = useToast();
  const [sel, setSel] = useState<string[]>(ctx.status.segmentos);
  const alternar = (id: string) => setSel((l) => (l.includes(id) ? l.filter((x) => x !== id) : [...l, id]));
  const chips = SEGMENTOS.filter((s) => sel.includes(s.id)).flatMap((s) => s.itens).filter((v, i, a) => a.indexOf(v) === i);
  const salvar = async () => {
    try {
      const s = await api.call(api.client.PUT("/onboarding/segmentos", { body: { segmentos: sel } }));
      qc.setQueryData(ONB_KEY, s);
      return true;
    } catch (e) {
      toast(msgErroLocal(e, "Não foi possível salvar. Tente de novo."), "erro");
      return false;
    }
  };
  return (
    <section className="cfg-scr" data-s="segmento">
      <Corpo icone={<Tag className="ic" />} titulo={`Como a ${ctx.me.loja_atual.nome || ctx.me.empresa} vende?`}
        lead="Escolha um ou mais. Ajustamos o dock, o Painel, os grupos de acesso e os próximos passos. Dá para mudar depois.">
        <div className="cfg-opts" role="group" aria-label="Como vocês vendem">
          {SEGMENTOS.map((s) => (
            <button key={s.id} type="button" className="cfg-opt" aria-pressed={sel.includes(s.id)} onClick={() => alternar(s.id)} data-testid={`cfg-seg-${s.id}`}>
              <span className="oi">{s.icone}</span>
              <span className="ot"><b>{s.nome}</b><small>{s.texto}</small></span>
              <span className="ock"><Check className="ic" weight="bold" /></span>
            </button>
          ))}
        </div>
        <div className="cfg-adj">
          <p>Com isso, deixamos à mão:</p>
          <div className="cfg-chips" aria-live="polite" data-testid="cfg-adj">
            {chips.length ? chips.map((c) => <span key={c} className="cfg-chip"><Check className="ic" weight="bold" />{c}</span>) : <span className="cfg-hint">Escolha um ramo para ver o que fica à mão.</span>}
          </div>
        </div>
      </Corpo>
      <Rodape ctx={ctx}>
        <span className="grow" />
        <Button type="button" className="primary xl" carregando={ctx.ocupado} disabled={!sel.length} onClick={() => void ctx.continuar(salvar)} data-testid="cfg-continuar">Continuar<Seta /></Button>
      </Rodape>
    </section>
  );
}

/* ---------- 4 · Lojas ---------- */
export function TelaLojas({ ctx }: { ctx: Ctx }) {
  const { me, loja } = ctx;
  const qc = useQueryClient();
  const toast = useToast();
  const lojas = useQuery({ queryKey: ["lojas-gestao"], queryFn: () => api.call(api.client.GET("/lojas/gestao")) });
  const [editando, setEditando] = useState(false);
  const [nome, setNome] = useState(me.loja_atual.nome);
  const [nova, setNova] = useState(false);
  const [novaSuja, setNovaSuja] = useState(false);
  const descarte = useDescarteDaLista(() => setNova(false), setNovaSuja);
  const [salvando, setSalvando] = useState(false);
  const [erros, setErros] = useState<Record<string, string>>({});
  const irParaErro = useIrParaErro();
  const mostrarErros = (f: Record<string, string>) => {
    setErros(f);
    irParaErro();
  };
  const atualizar = async () => {
    await Promise.all([qc.invalidateQueries({ queryKey: ["me"] }), qc.invalidateQueries({ queryKey: ["lojas-gestao"] })]);
  };
  const falha = (e: unknown, padrao: string) => {
    if (e instanceof ApiError && temErrosDeCampo(e)) mostrarErros(e.fields);
    toast(msgErroLocal(e, padrao), "erro");
  };

  const renomear = async () => {
    if (nome.trim().length < 2) return mostrarErros({ nome: "Informe o nome da loja." });
    setSalvando(true);
    setErros({});
    try {
      if (nome.trim() !== me.loja_atual.nome) await api.call(api.client.PUT("/lojas/{id}", { params: { path: { id: loja } }, body: { nome: nome.trim() } }));
      await atualizar();
      setEditando(false);
    } catch (e) {
      falha(e, "Não foi possível salvar a loja.");
    } finally {
      setSalvando(false);
    }
  };

  // «Continuar» desta tela não grava o nome em edição nem a loja nova: com algo digitado, pergunta antes
  useTelaSuja(ctx, (editando && nome !== me.loja_atual.nome) || (nova && novaSuja));
  const lista = lojas.data?.filter((l) => l.ativo) ?? [];
  return (
    <section className="cfg-scr" data-s="lojas">
      <Corpo icone={<Storefront className="ic" />} titulo="Estas são as suas lojas?" lead="A loja principal já veio do CNPJ. Tem mais pontos de venda ou um depósito? Adicione aqui.">
        <div data-testid="cfg-lojas">
          <AvisoAtualizar q={lojas} />
          {lojas.isPending && <Spinner />}
          {estadoDaLista(lojas, false) === "erro" && <ErroCarregar q={lojas} oque="as lojas" />}
          {lista.map((l) => {
            const principal = l.id === loja;
            return (
              <div className="cfg-loja" key={l.id} data-testid={principal ? "cfg-loja-principal" : "cfg-loja"}>
                <span className="li"><Storefront className="ic" /></span>
                <div className="lt">
                  {principal && editando ? (
                    <>
                      <Field label="Nome da loja" error={erros.nome}><Input value={nome} onChange={(e) => setNome(e.target.value)} data-testid="cfg-loja-nome" autoFocus /></Field>
                      <div className="ed">
                        <Button type="button" className="primary" carregando={salvando} onClick={() => void renomear()} data-testid="cfg-loja-salvar">Salvar</Button>
                        <button type="button" className="btn ghost" onClick={() => { setEditando(false); setNome(me.loja_atual.nome); setErros({}); }}>Cancelar</button>
                      </div>
                    </>
                  ) : (
                    <>
                      <b>{l.nome}{principal && <span className="cfg-tag acc">Principal</span>}</b>
                      <small>{enderecoEmLinha(l) || "Endereço ainda não informado"}{l.cnpj ? <><br />CNPJ {maskCNPJ(l.cnpj)}</> : null}</small>
                    </>
                  )}
                </div>
                {principal && !editando && <button type="button" className="cfg-ibtn" aria-label="Editar o nome da loja principal" onClick={() => setEditando(true)} data-testid="cfg-loja-editar"><DotsThree className="ic" weight="bold" /></button>}
              </div>
            );
          })}
        </div>
        {nova ? (
          <div className="cfg-nova" data-testid="cfg-nova">
            <NovaLoja lojas={lojas.data ?? []} aoSujo={descarte.aoSujo} aoAvisar={toast} aoCriar={atualizar} aoCancelar={() => void descarte.fechar()} />
          </div>
        ) : (
          <button type="button" className="cfg-add" onClick={() => { setNova(true); setErros({}); }} data-testid="cfg-add-loja"><Plus className="ic plus" weight="bold" />Outra loja</button>
        )}
        <p className="cfg-note"><Info className="ic" /><span>Filial com outro CNPJ? Informe o CNPJ dela que buscamos os dados do mesmo jeito.</span></p>
        {descarte.node}
      </Corpo>
      <Rodape ctx={ctx}>
        <span className="grow" />
        <Button type="button" className="primary xl" carregando={ctx.ocupado} onClick={() => void ctx.continuar(ctx.descartar)} data-testid="cfg-continuar">Continuar<Seta /></Button>
      </Rodape>
    </section>
  );
}

/* ---------- 5 · A cara da empresa ---------- */
export function TelaMarca({ ctx }: { ctx: Ctx }) {
  const { me, loja } = ctx;
  const qc = useQueryClient();
  const toast = useToast();
  const logo = useQuery({ queryKey: ["logo", loja], queryFn: () => api.call(api.client.GET("/lojas/{id}/logo", { params: { path: { id: loja } } })) });
  const [enviando, setEnviando] = useState(false);
  const [erro, setErro] = useState("");
  const [prop, setProp] = useState<ProporcaoLogo>("1:1");
  const [prefs, setPrefs] = useState(lerPrefs);
  const [auto, setAuto] = useState(false);
  const imagem = logo.data?.imagem;

  const enviar = async (arq: File | undefined, versao?: string) => {
    if (!arq) return;
    setErro("");
    if (arq.size > 2 * 1024 * 1024) return setErro("A imagem passa de 2 MB.");
    setEnviando(true);
    try {
      await api.upload(versao ? `/lojas/${loja}/logo?versao=${encodeURIComponent(versao)}` : `/lojas/${loja}/logo`, arq, arq.name, "PUT");
      await qc.invalidateQueries({ queryKey: ["logo"] });
    } catch (e) {
      setErro(msgErroLocal(e, "Não foi possível enviar a imagem."));
    } finally {
      setEnviando(false);
    }
  };
  const ajustar = async () => {
    if (!imagem) return;
    try {
      await enviar(await recortarLogo(imagem, prop), logo.data?.atualizado_em);
    } catch (e) {
      toast(msgErroLocal(e, "Não foi possível recortar a imagem."), "erro");
    }
  };
  // tema e densidade valem para este aparelho, na hora (os mesmos do menu da conta)
  const aplicar = (p: typeof prefs) => { setPrefs(p); aplicarPrefs(p); };
  const tema = (v: "light" | "dark" | "auto") => {
    setAuto(v === "auto");
    aplicar({ ...prefs, theme: v === "auto" ? (casa("(prefers-color-scheme: dark)") ? "dark" : "light") : v });
  };
  const nomeEmpresa = me.loja_atual.nome || me.empresa;
  return (
    <section className="cfg-scr" data-s="marca">
      <div className="cfg-body">
        <div className="cfg-marca">
          <div>
            <div className="cfg-ico" aria-hidden="true"><Palette className="ic" /></div>
            <h1 tabIndex={-1} data-cfg-titulo>A cara da empresa</h1>
            <p className="cfg-lead">A logomarca aparece no topo, nos pedidos e nas notas. Veja ao lado como fica.</p>
            <label className="cfg-drop" data-testid="cfg-drop">
              <span className="di">{enviando ? <span className="cfg-spin" /> : imagem ? <img src={imagem} alt="Logomarca enviada" data-testid="cfg-logo-img" /> : <UploadSimple className="ic" style={{ width: 26, height: 26 }} />}</span>
              <span><b>{imagem ? "Trocar a logomarca" : "Enviar a logomarca"}</b><small>PNG ou JPG, até 2 MB. Toque ou arraste.</small></span>
              <input type="file" accept="image/png,image/jpeg" hidden data-testid="cfg-logo-arquivo" onChange={(e) => { void enviar(e.target.files?.[0], logo.data?.atualizado_em); e.target.value = ""; }} />
            </label>
            {erro && <p className="cfg-err" role="alert">{erro}</p>}
            {/* sem isto a falha parecia empresa sem logomarca (TD-ERRO-LISTAS-e) */}
            <ErroOpcoes q={logo} oque="a logomarca atual" />
            {imagem && (
              <div className="cfg-crop">
                <div className="cfg-seg" role="group" aria-label="Proporção do corte">
                  <button type="button" aria-pressed={prop === "1:1"} onClick={() => setProp("1:1")}>Quadrado</button>
                  <button type="button" aria-pressed={prop === "16:7"} onClick={() => setProp("16:7")}>Retangular</button>
                </div>
                <button type="button" className="btn" disabled={enviando} onClick={() => void ajustar()} data-testid="cfg-cortar">Ajustar o corte</button>
              </div>
            )}
            <span className="cfg-lbl-sm">Tema</span>
            <div className="cfg-seg" role="group" aria-label="Tema" data-testid="cfg-tema">
              <button type="button" aria-pressed={!auto && prefs.theme !== "dark"} onClick={() => tema("light")}><Sun className="ic" />Claro</button>
              <button type="button" aria-pressed={!auto && prefs.theme === "dark"} onClick={() => tema("dark")}><Moon className="ic" />Escuro</button>
              <button type="button" aria-pressed={auto} onClick={() => tema("auto")}>Do aparelho</button>
            </div>
            <span className="cfg-lbl-sm">Densidade</span>
            <div className="cfg-seg" role="group" aria-label="Densidade" data-testid="cfg-dens">
              <button type="button" aria-pressed={prefs.density !== "compact"} onClick={() => aplicar({ ...prefs, density: "comfortable" })}>Confortável</button>
              <button type="button" aria-pressed={prefs.density === "compact"} onClick={() => aplicar({ ...prefs, density: "compact" })}>Compacta</button>
            </div>
          </div>
          <div>
            <div className="cfg-mini" data-dens={prefs.density === "compact" ? "compact" : "comfortable"} role="img" aria-label="Prévia do sistema com a sua marca">
              <div className="cfg-mini-top"><span className="ml">{imagem ? <img src={imagem} alt="" /> : nomeEmpresa.slice(0, 1).toUpperCase()}</span><span>{nomeEmpresa}</span><span className="ms" /><span className="ma" /></div>
              <div className="cfg-mini-b">
                <div className="cfg-mini-dock"><i className="on" /><i /><i /><i /><i /><i /></div>
                <div className="cfg-mini-c">
                  <div className="mk"><i /><b>R$ 4.820</b></div><div className="mk"><i /><b>37</b></div><div className="mk"><i /><b>R$ 130</b></div>
                  <div className="mg"><i style={{ height: "40%" }} /><i style={{ height: "62%" }} /><i style={{ height: "48%" }} /><i style={{ height: "75%" }} /><i style={{ height: "92%" }} /><i style={{ height: "58%" }} /><i style={{ height: "66%" }} /></div>
                </div>
              </div>
            </div>
            <p className="cfg-mini-cap">Prévia ao vivo · tema e densidade valem para você neste aparelho</p>
          </div>
        </div>
      </div>
      <Rodape ctx={ctx}>
        <span className="grow" />
        <Button type="button" className="primary xl" carregando={ctx.ocupado} onClick={() => void ctx.continuar()} data-testid="cfg-continuar">Continuar<Seta /></Button>
      </Rodape>
    </section>
  );
}
