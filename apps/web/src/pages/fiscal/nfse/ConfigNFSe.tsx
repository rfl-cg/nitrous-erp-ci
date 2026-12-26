import { acaoConflitoDeEdicao } from "../../../lib/versao-edicao";
import { msgCampos, msgErroSimples, temErrosDeCampo } from "../../../lib/erro";
import { ApiError } from "@nitrous/api-client";
import { useQueryClient } from "@tanstack/react-query";
import { Link, useNavigate } from "@tanstack/react-router";
import { Buildings, ClipboardText, Gear, ShieldCheck } from "@phosphor-icons/react";
import { useEffect, useState } from "react";
import { useLojaDoFormulario } from "../../../lib/loja-da-tela";
import { api, useCan, useMe } from "../../../lib/session";
import { dataBR, digits, formatDoc } from "../../../lib/format";
import { Assistente, useEtapas, type Etapa } from "../../../ui/Assistente";
import { Field, Input, Select, Spinner, Switch, useConfirm, useToast, Textarea } from "../../../ui/ui";
import { ErroCarregar, estadoDaLista } from "../../../ui/ErroCarregar";
import { OQUE } from "../../../lib/nomes-apoio";
import { RAIZ_ASSISTENTE, useIrParaErro } from "../../../lib/ir-para-erro";
import { FiscalTabs } from "../comum";
import { APURACOES, NATUREZAS_NFSE, NfseTabs, REGIMES_ESPECIAIS, REGIMES_NFSE, useConfigNFSe, type ConfigNFSeDados } from "./comum";

type Form = { ambiente: string; serie: string; ultimo: string; regime: string; regime_especial: string; apuracao: string; natureza: string; info_complementar: string; im: string };

export function ConfigNFSePage() {
  const me = useMe();
  const can = useCan();
  const toast = useToast();
  const qc = useQueryClient();
  const loja = useLojaDoFormulario(me.data?.loja_atual.id);
  const cfg = useConfigNFSe(loja);
  const nav = useNavigate();
  const [v, setV] = useState<Form | null>(null);
  // a loja do topo mudou sem nada digitado: copia a configuração da nova
  const [lojaCopiada, setLojaCopiada] = useState(loja);
  if (lojaCopiada !== loja) {
    setLojaCopiada(loja);
    setV(null);
  }
  const [versao, setVersao] = useState<string>();
  const [base, setBase] = useState("");
  const [erros, setErros] = useState<Record<string, string>>({});
  const [salvando, setSalvando] = useState(false);
  const editavel = can("fiscal.auxiliares.editar");
  const admin = can("*");
  const { confirm, node: nodeConfirm } = useConfirm();

  useEffect(() => {
    const c = cfg.data;
    if (!c || v) return;
    const ini = { ambiente: String(c.ambiente), serie: String(c.serie), ultimo: String(c.ultimo), regime: c.regime, regime_especial: String(c.regime_especial), apuracao: String(c.apuracao), natureza: c.natureza, info_complementar: c.info_complementar, im: c.im };
    setV(ini);
    setVersao(c.atualizado_em);
    setBase(JSON.stringify(ini));
  }, [cfg.data, v]);

  const etapas: Etapa[] = [
    { id: "dados", titulo: "Dados da empresa", icone: <Buildings />, texto: "Saem como prestador em todas as notas. Para mudar, use as Configurações fiscais; aqui só a inscrição municipal." },
    {
      id: "certificado",
      titulo: "Certificado digital",
      icone: <ShieldCheck />,
      texto: "O certificado A1 (arquivo, validade de um ano) assina as notas. Ele é o mesmo da NF-e e fica nas Configurações fiscais.",
      opcional: true,
      vazia: () => !cfg.data?.certificado,
      rotuloPular: "Configurar depois",
    },
    { id: "config", titulo: "Configurações", cabecalho: "Configurações de emissão", icone: <Gear />, texto: "Numeração, série, ambiente e regime tributário. Avançar salva as configurações da loja." },
    { id: "confirmacao", titulo: "Confirmação", icone: <ClipboardText />, texto: "Você pode voltar e mudar depois." },
  ];
  const et = useEtapas(etapas);
  // UX-22d: a inscrição municipal mora na etapa dos dados; a gravação roda ao sair das configurações
  const irParaErro = useIrParaErro(undefined, RAIZ_ASSISTENTE);

  // UX-51: esta tela É a configuração: sem ela não há o que mostrar, e o Spinner girava sem fim
  if (estadoDaLista(cfg, false) === "erro") return <ErroCarregar q={cfg} oque={OQUE.configNFSe} />;
  if (cfg.isLoading || !v || !cfg.data) return <Spinner />;
  const c = cfg.data;
  const set = (p: Partial<Form>) => setV({ ...v, ...p });
  const e = (k: string) => erros[k];
  const comApuracao = v.regime === "sn" || v.regime === "sn_excesso";
  const apuracoes = APURACOES.filter((a) => v.regime !== "sn_excesso" || a.value !== "1");

  // rtc-55: no Simples e no MEI a nota de produção sai sem o IBS/CBS, mesmo com a chave ligada.
  const semGrupo =
    c.regime === "sn" || c.regime === "sn_excesso"
      ? "No Simples Nacional a nota de produção sai sem o IBS e a CBS: o leiaute em vigor ainda não tem os campos do Simples."
      : c.regime === "mei"
        ? "No MEI a nota de produção sai sem o IBS e a CBS: a obrigação não foi confirmada em fonte oficial."
        : "";

  // Opções que nascem desligadas e que só o administrador muda; valem na hora, só na loja atual.
  const liberar = async (rota: "/fiscal/nfse/substituicao" | "/fiscal/nfse/obra" | "/fiscal/nfse/ibscbs-producao" | "/fiscal/nfse/ibscbs-homologacao" | "/fiscal/nfse/leiaute-102", ligada: boolean, nome: string, aviso: string, producao = false) => {
    if (ligada && !(await confirm(`Ligar ${nome}?`, aviso, "Ligar"))) return;
    try {
      const params = { query: { loja_id: c.loja_id } };
      await api.call(rota === "/fiscal/nfse/leiaute-102" ? api.client.PUT(rota, { params, body: { ligada, producao } }) : api.client.PUT(rota, { params, body: { ligada } }));
      await qc.invalidateQueries({ queryKey: ["nfse-config"] });
      toast("Configurações da NFS-e salvas");
    } catch (err) {
      toast(msgErroSimples(err, "Não foi possível mudar agora."), "erro");
    }
  };
  // Sem o envio do IBS/CBS, a nota 1.02 é rejeitada a partir da data do regime (E0855): o diálogo avisa antes de ligar.
  const e0855 = (chave: string) =>
    ` A partir da competência ${c.regime === "normal" ? "01/10/2026" : "01/01/2027"} a Sefin rejeita a nota 1.02 sem IBS/CBS (E0855): ligue também a chave ${chave}.`;
  const e0855Homologacao = c.ibscbs_modo === "emitir" || c.ibscbs_homologacao ? "" : e0855("«IBS/CBS na NFS-e de homologação», que não muda a produção");
  const e0855Producao = c.ibscbs_modo === "emitir" ? "" : e0855("«IBS/CBS na NFS-e de produção»");
  const opcoes = [
    { teste: "config-substituicao", rota: "/fiscal/nfse/substituicao", ligada: c.substituicao, titulo: "Substituição de NFS-e", nome: "a substituição de NFS-e",
      texto: "Permite trocar uma NFS-e aprovada por outra corrigida.", aviso: "Quem emite notas nesta loja passa a poder substituir uma NFS-e aprovada. Ao autorizar a substituta, a Sefin cancela a original." },
    { teste: "config-obra", rota: "/fiscal/nfse/obra", ligada: c.obra, titulo: "Dados de obra (construção civil)", nome: "os dados de obra",
      texto: "Pede o CNO/CEI, o CIB ou o endereço da obra nos serviços de construção civil e envia na NFS-e.", aviso: "Nos serviços de construção civil desta loja, a NFS-e passa a exigir os dados da obra e a enviá-los à Sefin." },
    { teste: "config-ibscbs", rota: "/fiscal/nfse/ibscbs-producao", ligada: c.ibscbs_producao && c.ibscbs_modo === "emitir", titulo: "IBS/CBS na NFS-e de produção", nome: "o IBS/CBS em produção",
      texto: semGrupo || "Envia o IBS e a CBS (Reforma Tributária) nas NFS-e de produção desta loja. Os valores são calculados pela Sefin.",
      aviso: semGrupo
        ? `${semGrupo} Ligar faz só as notas de homologação levarem o IBS/CBS.`
        : "As NFS-e de produção e de homologação desta loja passam a levar o IBS/CBS. Cada serviço precisa do NBS e, quando houver mais de uma classificação, da escolha na atividade ou na nota. Confira a classificação antes de ligar." },
    { teste: "config-ibscbs-homologacao", rota: "/fiscal/nfse/ibscbs-homologacao", ligada: c.ibscbs_homologacao, titulo: "IBS/CBS na NFS-e de homologação", nome: "o IBS/CBS em homologação",
      texto: "Só para testar: as NFS-e de homologação desta loja levam o IBS e a CBS. As de produção não mudam.",
      aviso: "As notas de homologação desta loja passam a levar o IBS/CBS e cada serviço precisa do NBS. As de produção não mudam." },
    { teste: "config-leiaute102-homologacao", rota: "/fiscal/nfse/leiaute-102", ligada: c.leiaute102_homologacao, titulo: "Leiaute 1.02 na homologação", nome: "o leiaute 1.02 em homologação",
      texto: "Envia as NFS-e de homologação desta loja no leiaute 1.02 (NT 009), o que o portal da NFS-e publica hoje para a produção restrita.",
      aviso: `As notas de homologação desta loja passam a sair no leiaute 1.02. As de produção não mudam.${e0855Homologacao}` },
    { teste: "config-leiaute102-producao", rota: "/fiscal/nfse/leiaute-102", producao: true, ligada: c.leiaute102_producao, titulo: "Leiaute 1.02 na produção", nome: "o leiaute 1.02 em produção",
      indisponivel: c.leiaute102_producao_indisponivel,
      texto: c.leiaute102_producao_indisponivel || "Envia as NFS-e de produção desta loja no leiaute 1.02. Desligado, seguem no 1.01, que a Sefin continua aceitando.",
      aviso: `As notas de produção desta loja passam a sair no leiaute 1.02.${e0855Producao}` },
  ] as const;

  const salvar = async () => {
    setSalvando(true);
    setErros({});
    try {
      const body: ConfigNFSeDados = {
        versao,
        ambiente: Number(v.ambiente) as 1,
        serie: Number(v.serie) || 0,
        ultimo: Number(v.ultimo) || 0,
        regime: v.regime as "sn",
        regime_especial: Number(v.regime_especial) as 0,
        apuracao: (comApuracao ? Number(v.apuracao) : 0) as 0,
        natureza: v.natureza,
        info_complementar: v.info_complementar,
        im: v.im,
      };
      const salvo = await api.call(api.client.PUT("/fiscal/nfse/config", { params: { query: { loja_id: c.loja_id } }, body }));
      await qc.invalidateQueries({ queryKey: ["nfse-config"] });
      setVersao(salvo.atualizado_em);
      setBase(JSON.stringify(v));
      toast("Configurações da NFS-e salvas");
      return true;
    } catch (err) {
      if (err instanceof ApiError) {
        setErros(err.fields);
        toast(msgCampos(err), "erro", acaoConflitoDeEdicao(err));
        if (temErrosDeCampo(err)) irParaErro((el) => et.irParaErro(el));
      } else toast("Não foi possível salvar agora.", "erro");
      return false;
    } finally {
      setSalvando(false);
    }
  };
  const pronto = c.pendencias.length === 0;

  const confirmacao = (
        <section className="fsec">
          {pronto ? (
            <div className="nfse-pronto" data-testid="nfse-pronto">
              <span className="selo">Tudo pronto</span>
              <h2 style={{ margin: 0 }}>Você já pode emitir as suas notas fiscais de serviço.</h2>
              <p className="muted" style={{ margin: 0 }}>
                {c.ambiente === 1 ? "Ambiente de produção: as notas têm valor fiscal." : "Ambiente de homologação: as notas não têm valor fiscal."}
                {c.emissor === "simulado" && " Emissor simulado: nada é enviado à Sefin."}
              </p>
              {can("fiscal.nfse.criar") && (
                <Link to="/fiscal/nfse/novo" className="btn primary" data-testid="primeira-nota">
                  Nova NFS-e
                </Link>
              )}
            </div>
          ) : (
            <>
              <h3 style={{ margin: 0 }}>Ainda falta</h3>
              <p className="muted">Resolva o que está abaixo para poder emitir.</p>
              <ul className="nfse-pend" data-testid="nfse-pendencias">
                {c.pendencias.map((p) => (
                  <li key={p}>{p}</li>
                ))}
              </ul>
            </>
          )}
        </section>
  );

  return (
    <>
      <div className="page-head reveal">
        <div>
          <div className="eyebrow">Fiscal</div>
          <h1>Configurar a emissão de NFS-e</h1>
        </div>
      </div>
      <FiscalTabs />
      <NfseTabs />
      <p className="muted reveal" style={{ margin: "14px 0" }}>
        NFS-e pelo <b>padrão nacional</b> (Sefin Nacional): o certificado A1 da loja assina as notas, sem usuário e senha da prefeitura. Valem para a loja {c.loja_nome}.
      </p>
      <Assistente
        titulo="Configurar a NFS-e"
        et={et}
        testidProximo="nfse-avancar"
        descartar={{ titulo: "Descartar as alterações?", texto: "O que você digitou e ainda não salvou será perdido.", rotulo: "Descartar" }}
        sujo={() => JSON.stringify(v) !== base}
        onFechar={() => nav({ to: "/fiscal/nfse" })}
        antesDeAvancar={(de) => (de.id === "config" && editavel ? salvar() : true)}
        salvar={() => nav({ to: "/fiscal/nfse" })}
        salvando={salvando}
        rotuloSalvar="Ir para as notas"
        revisao={{ id: "confirmacao", conteudo: confirmacao }}
      >
      <section className="fsec" data-etapa="dados">
          <header>
            <h2>Dados da empresa</h2>
            <p>Saem como prestador em todas as notas. Para mudar, use as Configurações fiscais; aqui só a inscrição municipal.</p>
          </header>
          <div className="fgrid g4">
            <Field label="Razão social" span={2}>
              <Input value={c.empresa.razao_social} readOnly aria-label="Razão social" />
            </Field>
            <Field label="Nome fantasia">
              <Input value={c.empresa.fantasia} readOnly aria-label="Nome fantasia" />
            </Field>
            <Field label="CNPJ">
              <Input value={formatDoc(c.empresa.cnpj)} readOnly aria-label="CNPJ" />
            </Field>
            <Field label="Inscrição municipal" error={e("im")}>
              <Input value={v.im} onChange={(ev) => set({ im: ev.target.value })} disabled={!editavel} aria-label="Inscrição municipal" data-testid="nfse-im" />
            </Field>
            <Field label="CNAE principal">
              <Input value={c.empresa.cnae} readOnly aria-label="CNAE principal" />
            </Field>
            <Field label="Município">
              <Input value={`${c.empresa.cidade}${c.empresa.uf ? ` / ${c.empresa.uf}` : ""}`} readOnly aria-label="Município" />
            </Field>
            <Field label="Código IBGE">
              <Input value={c.empresa.codigo_municipio} readOnly aria-label="Código IBGE" />
            </Field>
          </div>
          <div style={{ marginTop: 12 }}>
            <Link to="/fiscal/auxiliares" className="btn ghost">
              Alterar nas Configurações fiscais
            </Link>
          </div>
        </section>

      <section className="fsec" data-etapa="certificado">
          <header>
            <h2>Certificado digital</h2>
            <p>O certificado A1 (arquivo, validade de um ano) assina as notas. Ele é o mesmo da NF-e e fica nas Configurações fiscais.</p>
          </header>
          {c.certificado ? (
            <div className="fis-cert">
              <span className={`selo ${c.certificado.situacao}`}>{c.certificado.situacao === "valido" ? "Válido" : c.certificado.situacao === "vencendo" ? "Vencendo" : "Vencido"}</span>
              <span>
                {c.certificado.titular} · válido até <b>{dataBR(c.certificado.valido_ate)}</b>
              </span>
            </div>
          ) : (
            <div className="note warn">{c.emissor === "simulado" ? "Nenhum certificado A1 enviado. O emissor simulado não exige certificado." : "Nenhum certificado A1 enviado para esta loja, ou você não tem permissão para ver o certificado."}</div>
          )}
          <div style={{ marginTop: 12 }}>
            <Link to="/fiscal/auxiliares" className="btn ghost">
              Enviar ou trocar o certificado
            </Link>
          </div>
        </section>

      <section className="fsec" data-etapa="config">
          <header>
            <h2>Configurações de emissão</h2>
            <p>Numeração, série, ambiente e regime tributário.</p>
          </header>
          <div className="fgrid g4">
            <Field label="Último RPS (nº da DPS)" req hint="A próxima nota usa o seguinte" error={e("ultimo")}>
              <Input className="num" value={v.ultimo} onChange={(ev) => set({ ultimo: digits(ev.target.value) })} disabled={!editavel} aria-label="Último RPS" data-testid="nfse-ultimo" />
            </Field>
            <Field label="Série do RPS" req error={e("serie")}>
              <Input className="num" value={v.serie} onChange={(ev) => set({ serie: digits(ev.target.value) })} disabled={!editavel} aria-label="Série do RPS" data-testid="nfse-serie" />
            </Field>
            <Field label="Ambiente" req error={e("ambiente")}>
              <Select value={v.ambiente} onChange={(ev) => set({ ambiente: ev.target.value })} disabled={!editavel} options={[{ value: "2", label: "Homologação" }, { value: "1", label: "Produção" }]} aria-label="Ambiente" data-testid="nfse-ambiente" />
            </Field>
            <Field label="Layout da NFS-e" hint="Padrão nacional: sem integradora">
              <Select value="nacional" disabled options={[{ value: "nacional", label: "Nacional" }]} aria-label="Layout da NFS-e" />
            </Field>
            <Field label="Regime tributário" req span={2} error={e("regime")}>
              <Select value={v.regime} onChange={(ev) => set({ regime: ev.target.value, apuracao: ev.target.value === "sn_excesso" && v.apuracao === "1" ? "2" : v.apuracao })} disabled={!editavel} options={REGIMES_NFSE} aria-label="Regime tributário" data-testid="nfse-regime" />
            </Field>
            <Field label="Regime especial de tributação" span={2} error={e("regime_especial")}>
              <Select value={v.regime_especial} onChange={(ev) => set({ regime_especial: ev.target.value })} disabled={!editavel} options={REGIMES_ESPECIAIS} aria-label="Regime especial de tributação" />
            </Field>
            <Field label="Natureza de operação padrão" req span={2} error={e("natureza")}>
              <Select value={v.natureza} onChange={(ev) => set({ natureza: ev.target.value })} disabled={!editavel} options={NATUREZAS_NFSE} aria-label="Natureza de operação padrão" />
            </Field>
            {comApuracao && (
              <Field label="Apuração dos tributos" req span={2} error={e("apuracao")}>
                <Select value={v.apuracao} onChange={(ev) => set({ apuracao: ev.target.value })} disabled={!editavel} placeholder="Selecione" options={apuracoes} aria-label="Apuração dos tributos" data-testid="nfse-apuracao" />
              </Field>
            )}
          </div>
          <div style={{ marginTop: 12 }}>
            <Field label="Informações complementares" hint="Saem em toda NFS-e emitida" error={e("info_complementar")}>
              <Textarea rows={3} style={{ width: "100%" }} value={v.info_complementar} onChange={(ev) => set({ info_complementar: ev.target.value })} disabled={!editavel} aria-label="Informações complementares da NFS-e" />
            </Field>
          </div>
          {!editavel && <p className="muted">Você pode ver, mas não alterar: falta a permissão de editar os impostos e o certificado.</p>}
          <div className="note" style={{ marginTop: 14 }} data-testid="nfse-ibscbs-prazos">
            <div style={{ minWidth: 0 }}>
              <b>IBS/CBS na NFS-e: a partir de quando é obrigatório</b>
              <ul style={{ margin: "6px 0", paddingLeft: 18 }}>
                {c.ibscbs_prazos.map((p) => (
                  <li key={p.data}>
                    <b>{dataBR(p.data)}</b>: {p.servicos}
                  </li>
                ))}
              </ul>
              {c.ibscbs_fonte}
            </div>
          </div>
          {opcoes
            .filter((o) => admin || o.ligada)
            .map((o) => (
              <div key={o.teste} style={{ marginTop: 14 }} data-testid={o.teste}>
                <div style={{ display: "flex", gap: 10, alignItems: "center", flexWrap: "wrap" }}>
                  <Switch checked={o.ligada} onChange={(v) => void liberar(o.rota, v, o.nome, o.aviso, "producao" in o)} label={o.titulo} disabled={!admin || ("indisponivel" in o && !!o.indisponivel && !o.ligada)} />
                  <b>{o.titulo}</b>
                </div>
                <p className="muted" style={{ margin: "6px 0 0" }}>
                  {o.texto} {admin ? "Vale assim que você muda, só nesta loja." : "Só um administrador liga ou desliga."}
                </p>
              </div>
            ))}
        </section>

      </Assistente>
      {nodeConfirm}
    </>
  );
}
