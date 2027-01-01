// Configurações da NFS-e no celular (CEL-15B): assistente em 4 passos (`Passos` / `Tela`) usando `useConfigNFSeForm`.
import { CheckCircle, Warning } from "@phosphor-icons/react";
import { Link } from "@tanstack/react-router";
import { dataBR, digits, formatDoc } from "../../../lib/format";
import { OQUE } from "../../../lib/nomes-apoio";
import { useSaidaSegura } from "../../../lib/saida-segura";
import { RodapeTarefa } from "../../../ui/celular/Barra";
import { EsqueletoLista } from "../../../ui/celular/Estados";
import { Tela } from "../../../ui/celular/Tela";
import { Topo } from "../../../ui/celular/Topo";
import { ErroCarregar, estadoDaLista } from "../../../ui/ErroCarregar";
import { Field, Input, Select, Switch, Textarea } from "../../../ui/ui";
import { APURACOES, NATUREZAS_NFSE, REGIMES_ESPECIAIS, REGIMES_NFSE } from "../nfse/comum";
import { useConfigNFSeForm, type FormConfigNfse } from "../nfse/nfseRegras";
import { CamadaDetalhe } from "./comum-15b";
import "./cel-15b.css";

const PASSOS_TITULOS = ["Dados da empresa", "Certificado digital", "Configurações de emissão", "Confirmação"] as const;

export default function ConfigNfseCelular() {
  const s = useConfigNFSeForm([
    { id: "dados", titulo: "Dados da empresa", icone: null, texto: "" },
    { id: "certificado", titulo: "Certificado digital", icone: null, texto: "", opcional: true },
    { id: "config", titulo: "Configurações", icone: null, texto: "" },
    { id: "confirmacao", titulo: "Confirmação", icone: null, texto: "" },
  ]);
  const saida = useSaidaSegura(s.sujo);

  if (estadoDaLista(s.cfg, false) === "erro") {
    return (
      <div className="f15b">
        <Tela nome="nfse-config" topo={<Topo titulo="Configurar a emissão de NFS-e" aoVoltar={() => void s.nav({ to: "/fiscal/nfse" })} />}>
          <ErroCarregar q={s.cfg} oque={OQUE.configNFSe} />
        </Tela>
      </div>
    );
  }
  if (s.cfg.isLoading || !s.v || !s.cfg.data) {
    return (
      <div className="f15b">
        <Tela nome="nfse-config" topo={<Topo titulo="Configurar a emissão de NFS-e" aoVoltar={() => void s.nav({ to: "/fiscal/nfse" })} />}>
          <EsqueletoLista />
        </Tela>
      </div>
    );
  }

  const c = s.cfg.data;
  const v = s.v;
  const set = (p: Partial<FormConfigNfse>) => s.setV({ ...v, ...p });
  const e = (k: string) => s.erros[k];
  const comApuracao = v.regime === "sn" || v.regime === "sn_excesso";
  const apuracoes = APURACOES.filter((a) => v.regime !== "sn_excesso" || a.value !== "1");

  const semGrupo =
    c.regime === "sn" || c.regime === "sn_excesso"
      ? "No Simples Nacional, a nota de produção é emitida sem o IBS e a CBS: o leiaute em vigor ainda não tem os campos do Simples."
      : c.regime === "mei"
        ? "No MEI, a nota de produção é emitida sem o IBS e a CBS: a obrigação não foi confirmada em fonte oficial."
        : "";

  const e0855 = (chave: string) =>
    ` A partir da competência ${c.regime === "normal" ? "01/10/2026" : "01/01/2027"} a Sefin rejeita a nota 1.02 sem IBS/CBS (E0855): ative também a opção ${chave}.`;
  const e0855Homologacao = c.ibscbs_modo === "emitir" || c.ibscbs_homologacao ? "" : e0855("«IBS/CBS na NFS-e de homologação», que não altera a produção");
  const e0855Producao = c.ibscbs_modo === "emitir" ? "" : e0855("«IBS/CBS na NFS-e de produção»");

  const opcoes = [
    { teste: "config-substituicao", rota: "/fiscal/nfse/substituicao", ligada: c.substituicao, titulo: "Substituição de NFS-e", nome: "a substituição de NFS-e",
      texto: "Permite substituir uma NFS-e aprovada por outra corrigida.", aviso: "Os usuários emissores desta loja passam a poder substituir uma NFS-e aprovada. Ao autorizar a substituta, a Sefin cancela a original." },
    { teste: "config-obra", rota: "/fiscal/nfse/obra", ligada: c.obra, titulo: "Dados de obra (construção civil)", nome: "os dados de obra",
      texto: "Solicita o CNO/CEI, o CIB ou o endereço da obra nos serviços de construção civil e envia na NFS-e.", aviso: "Nos serviços de construção civil desta loja, a NFS-e passa a exigir os dados da obra e a enviá-los à Sefin." },
    { teste: "config-ibscbs", rota: "/fiscal/nfse/ibscbs-producao", ligada: c.ibscbs_producao && c.ibscbs_modo === "emitir", titulo: "IBS/CBS na NFS-e de produção", nome: "o IBS/CBS em produção",
      texto: semGrupo || "Envia o IBS e a CBS (Reforma Tributária) nas NFS-e de produção desta loja. Os valores são calculados pela Sefin.",
      aviso: semGrupo
        ? `${semGrupo} A ativação inclui o IBS/CBS apenas nas notas de homologação.`
        : "As NFS-e de produção e de homologação desta loja passam a incluir o IBS/CBS. Cada serviço precisa do NBS e, quando houver mais de uma classificação, da seleção na atividade ou na nota. Confira a classificação antes de ativar." },
    { teste: "config-ibscbs-homologacao", rota: "/fiscal/nfse/ibscbs-homologacao", ligada: c.ibscbs_homologacao, titulo: "IBS/CBS na NFS-e de homologação", nome: "o IBS/CBS em homologação",
      texto: "Apenas para testes: as NFS-e de homologação desta loja incluem o IBS e a CBS. As de produção não são alteradas.",
      aviso: "As notas de homologação desta loja passam a incluir o IBS/CBS e cada serviço precisa do NBS. As de produção não são alteradas." },
    { teste: "config-leiaute102-homologacao", rota: "/fiscal/nfse/leiaute-102", ligada: c.leiaute102_homologacao, titulo: "Leiaute 1.02 na homologação", nome: "o leiaute 1.02 em homologação",
      texto: "Envia as NFS-e de homologação desta loja no leiaute 1.02 (NT 009), o que o portal da NFS-e publica hoje para a produção restrita.",
      aviso: `As notas de homologação desta loja passam a ser emitidas no leiaute 1.02. As de produção não são alteradas.${e0855Homologacao}` },
    { teste: "config-leiaute102-producao", rota: "/fiscal/nfse/leiaute-102", producao: true, ligada: c.leiaute102_producao, titulo: "Leiaute 1.02 na produção", nome: "o leiaute 1.02 em produção",
      indisponivel: c.leiaute102_producao_indisponivel,
      texto: c.leiaute102_producao_indisponivel || "Envia as NFS-e de produção desta loja no leiaute 1.02. Desativado, seguem no 1.01, que a Sefin continua aceitando.",
      aviso: `As notas de produção desta loja passam a ser emitidas no leiaute 1.02.${e0855Producao}` },
  ] as const;

  const passo = s.passoCel;
  const pronto = c.pendencias.length === 0;

  const voltar = async () => {
    if (passo > 0) {
      s.setPassoCel(passo - 1);
      return;
    }
    if (s.sujo && !(await saida.confirmar())) return;
    void s.nav({ to: "/fiscal/nfse" });
  };

  const avancar = async () => {
    if (passo === 2 && s.editavel) {
      const ok = await s.salvar((campos) => {
        if ("im" in campos) s.setPassoCel(0);
      });
      if (!ok) return;
      s.setPassoCel(3);
      return;
    }
    if (passo < 3) {
      s.setPassoCel(passo + 1);
      return;
    }
    saida.liberar();
    void s.nav({ to: "/fiscal/nfse" });
  };

  const rotuloPrincipal =
    passo === 1 && !c.certificado
      ? "Configurar depois"
      : passo === 2
        ? s.editavel ? "Salvar e continuar" : "Continuar"
        : passo === 3
          ? "Ir para as notas"
          : "Continuar";

  return (
    <div className="f15b">
      {/* Camada de passo registrada em filho antes de qualquer diálogo/folha */}
      {passo > 0 && <CamadaDetalhe aberta aoFechar={() => s.setPassoCel(passo - 1)} />}
      <Tela
        nome="nfse-config"
        topo={
          <Topo
            titulo="Configurar a emissão de NFS-e"
            subtitulo={`Etapa ${passo + 1} de 4 · ${PASSOS_TITULOS[passo]}`}
            aoVoltar={() => void voltar()}
          />
        }
        rodape={
          <RodapeTarefa
            secundaria={passo > 0 ? { rotulo: "Voltar", aoTocar: () => s.setPassoCel(passo - 1) } : undefined}
            acao={{
              id: `nfse-cfg-passo-${passo}`,
              rotulo: rotuloPrincipal,
              carregando: s.salvando,
              aoTocar: avancar,
              testid: "nfse-avancar",
            }}
          />
        }
      >
        <p className="f15b-mudo">
          NFS-e pelo <b>padrão nacional</b> (Sefin Nacional): o certificado A1 da loja assina as notas. Valem para a loja {c.loja_nome}.
        </p>

        {passo === 0 && (
          <div className="cel-cartao f15b-cartao">
            <h2>Dados da empresa</h2>
            <p className="f15b-mudo">Identificam o prestador em todas as notas. Para alterar os demais dados, use Configurações fiscais.</p>
            <Field label="Razão social"><Input value={c.empresa.razao_social} readOnly aria-label="Razão social" /></Field>
            <Field label="Nome fantasia"><Input value={c.empresa.fantasia} readOnly aria-label="Nome fantasia" /></Field>
            <Field label="CNPJ"><Input value={formatDoc(c.empresa.cnpj)} readOnly aria-label="CNPJ" /></Field>
            <Field label="Inscrição municipal" error={e("im")}>
              <Input value={v.im} onChange={(ev) => set({ im: ev.target.value })} disabled={!s.editavel} aria-label="Inscrição municipal" data-testid="nfse-im" />
            </Field>
            <div className="f15b-par">
              <Field label="CNAE principal"><Input value={c.empresa.cnae} readOnly aria-label="CNAE principal" /></Field>
              <Field label="Código IBGE"><Input value={c.empresa.codigo_municipio} readOnly aria-label="Código IBGE" /></Field>
            </div>
            <Field label="Município"><Input value={`${c.empresa.cidade}${c.empresa.uf ? ` / ${c.empresa.uf}` : ""}`} readOnly aria-label="Município" /></Field>
            <div className="f15b-acoes">
              <Link to="/fiscal/auxiliares" className="btn cel-bt">Alterar nas Configurações fiscais</Link>
            </div>
          </div>
        )}

        {passo === 1 && (
          <div className="cel-cartao f15b-cartao">
            <h2>Certificado digital</h2>
            <p className="f15b-mudo">O certificado A1 (validade de um ano) assina as notas. Ele é o mesmo da NF-e e fica nas Configurações fiscais.</p>
            {c.certificado ? (
              <div className="f15b-aviso" data-tom={c.certificado.situacao === "valido" ? "sucesso" : undefined}>
                <span><b>{c.certificado.situacao === "valido" ? "Válido" : c.certificado.situacao === "vencendo" ? "Vencendo" : "Vencido"}</b></span>
                <span>{c.certificado.titular} · válido até <b>{dataBR(c.certificado.valido_ate)}</b></span>
              </div>
            ) : (
              <div className="f15b-aviso">
                {c.emissor === "simulado" ? "Nenhum certificado A1 enviado. O emissor simulado não exige certificado." : "Nenhum certificado A1 enviado para esta loja, ou você não tem permissão para ver o certificado."}
              </div>
            )}
            <div className="f15b-acoes">
              <Link to="/fiscal/auxiliares" search={{ aba: "certificado" } as never} className="btn cel-bt">Enviar ou substituir o certificado</Link>
            </div>
          </div>
        )}

        {passo === 2 && (
          <div className="f15b-form">
            <div className="cel-cartao f15b-cartao">
              <h2>Configurações de emissão</h2>
              <div className="f15b-par">
                <Field label="Último RPS (nº da DPS)" req hint="A próxima nota usa o número seguinte" error={e("ultimo")}>
                  <Input className="num" inputMode="numeric" value={v.ultimo} onChange={(ev) => set({ ultimo: digits(ev.target.value) })} disabled={!s.editavel} aria-label="Último RPS" data-testid="nfse-ultimo" />
                </Field>
                <Field label="Série do RPS" req error={e("serie")}>
                  <Input className="num" inputMode="numeric" value={v.serie} onChange={(ev) => set({ serie: digits(ev.target.value) })} disabled={!s.editavel} aria-label="Série do RPS" data-testid="nfse-serie" />
                </Field>
              </div>
              <div className="f15b-par">
                <Field label="Ambiente" req error={e("ambiente")}>
                  <Select value={v.ambiente} onChange={(ev) => set({ ambiente: ev.target.value })} disabled={!s.editavel} options={[{ value: "2", label: "Homologação" }, { value: "1", label: "Produção" }]} aria-label="Ambiente" data-testid="nfse-ambiente" />
                </Field>
                <Field label="Layout da NFS-e" hint="Padrão nacional">
                  <Select value="nacional" disabled options={[{ value: "nacional", label: "Nacional" }]} aria-label="Layout da NFS-e" />
                </Field>
              </div>
              <Field label="Regime tributário" req error={e("regime")}>
                <Select value={v.regime} onChange={(ev) => set({ regime: ev.target.value, apuracao: ev.target.value === "sn_excesso" && v.apuracao === "1" ? "2" : v.apuracao })} disabled={!s.editavel} options={REGIMES_NFSE} aria-label="Regime tributário" data-testid="nfse-regime" />
              </Field>
              <Field label="Regime especial de tributação" error={e("regime_especial")}>
                <Select value={v.regime_especial} onChange={(ev) => set({ regime_especial: ev.target.value })} disabled={!s.editavel} options={REGIMES_ESPECIAIS} aria-label="Regime especial de tributação" />
              </Field>
              <Field label="Natureza de operação padrão" req error={e("natureza")}>
                <Select value={v.natureza} onChange={(ev) => set({ natureza: ev.target.value })} disabled={!s.editavel} options={NATUREZAS_NFSE} aria-label="Natureza de operação padrão" />
              </Field>
              {comApuracao && (
                <Field label="Apuração dos tributos" req error={e("apuracao")}>
                  <Select value={v.apuracao} onChange={(ev) => set({ apuracao: ev.target.value })} disabled={!s.editavel} placeholder="Selecione" options={apuracoes} aria-label="Apuração dos tributos" data-testid="nfse-apuracao" />
                </Field>
              )}
              <Field label="Informações complementares" hint="Incluídas em toda NFS-e emitida" error={e("info_complementar")}>
                <Textarea rows={3} value={v.info_complementar} onChange={(ev) => set({ info_complementar: ev.target.value })} disabled={!s.editavel} aria-label="Informações complementares da NFS-e" />
              </Field>
              {!s.editavel && <p className="f15b-mudo">É possível visualizar, mas não alterar: falta a permissão de editar os impostos e o certificado.</p>}
            </div>

            <div className="f15b-aviso" data-tom="info" data-testid="nfse-ibscbs-prazos">
              <b>IBS/CBS na NFS-e: a partir de quando é obrigatório</b>
              <ul>
                {c.ibscbs_prazos.map((p) => (
                  <li key={p.data}><b>{dataBR(p.data)}</b>: {p.servicos}</li>
                ))}
              </ul>
              <span className="f15b-mudo">{c.ibscbs_fonte}</span>
            </div>

            <div className="cel-cartao f15b-cartao">
              <h2>Recursos da loja</h2>
              {opcoes
                .filter((o) => s.admin || o.ligada)
                .map((o) => (
                  <div key={o.teste} className="f15b-sw-row" data-testid={o.teste}>
                    <div className="f15b-sw-tx">
                      <strong>{o.titulo}</strong>
                      <small>{o.texto} {s.admin ? "Aplicado imediatamente, apenas nesta loja." : "Apenas um administrador pode alterar."}</small>
                    </div>
                    <Switch
                      checked={o.ligada}
                      onChange={(lig) => void s.liberar(o.rota, lig, o.nome, o.aviso, "producao" in o)}
                      label={o.titulo}
                      disabled={!s.admin || ("indisponivel" in o && !!o.indisponivel && !o.ligada)}
                    />
                  </div>
                ))}
            </div>
          </div>
        )}

        {passo === 3 && (
          <div className="cel-cartao f15b-cartao">
            {pronto ? (
              <div className="f15b-aviso" data-tom="sucesso" data-testid="nfse-pronto">
                <div className="f15b-aviso-topo">
                  <CheckCircle aria-hidden="true" weight="fill" />
                  <span>Tudo pronto para emitir NFS-e</span>
                </div>
                <span>
                  {c.ambiente === 1 ? "Ambiente de produção: as notas têm valor fiscal." : "Ambiente de homologação: as notas não têm valor fiscal."}
                  {c.emissor === "simulado" && " Emissor simulado: nada é enviado à Sefin."}
                </span>
                {s.can("fiscal.nfse.criar") && (
                  <div className="f15b-acoes">
                    <Link to="/fiscal/nfse/novo" className="btn primary cel-bt" data-testid="primeira-nota">Nova NFS-e</Link>
                  </div>
                )}
              </div>
            ) : (
              <div className="f15b-aviso" data-testid="nfse-pendencias">
                <div className="f15b-aviso-topo">
                  <Warning aria-hidden="true" />
                  <span>Pendências para emissão</span>
                </div>
                <ul>{c.pendencias.map((p) => <li key={p}>{p}</li>)}</ul>
              </div>
            )}
          </div>
        )}
      </Tela>
      {saida.node}
      {s.nodeConfirm}
    </div>
  );
}
