import { escolherDocumento, modoToque } from "../../../lib/documentos";
import { abrirBlobEmAba } from "../../../lib/format";
import type { Schemas } from "@nitrous/api-client";
import { useQuery } from "@tanstack/react-query";
import { useNavigate, useRouterState } from "@tanstack/react-router";
import { api, useCan } from "../../../lib/session";
import { Tabs } from "../../../ui/ui";
import { ErroOpcoes } from "../../../ui/ErroCarregar";
import { SO_AVISA, type OpcoesAviso } from "../../../lib/query-client";
import "../comum";
import "./nfse.css";
import { paraInputDataHora } from "../../../lib/datas";

export type NotaServico = Schemas["NotaServico"];
export type NotaServicoInput = Schemas["NotaServicoInput"];
export type NotaServicoResumo = Schemas["NotaServicoResumo"];
export type TomadorServico = Schemas["TomadorServico"];
export type ObraServico = Schemas["ObraServico"];
export type ConfigNFSeDados = Schemas["ConfigNFSeDados"];
export type AtividadeServico = Schemas["AtividadeServico"];

export const STATUS_NFSE: Record<string, { nome: string; cor: string }> = {
  aberta: { nome: "Em aberto", cor: "cinza" },
  enviando: { nome: "Enviando", cor: "azul" },
  aprovada: { nome: "Aprovada", cor: "verde" },
  reprovada: { nome: "Reprovada", cor: "laranja" },
  cancelada: { nome: "Cancelada", cor: "vermelho" },
  denegada: { nome: "Denegada", cor: "vermelho" },
};

export const NATUREZAS_NFSE = [
  { value: "tributacao_municipio", label: "Tributação no município" },
  { value: "tributacao_fora", label: "Tributação fora do município" },
  { value: "trbc", label: "Tributada com redução da base de cálculo (TRBC)" },
  { value: "imune", label: "Imune" },
  { value: "susp_judicial", label: "Exigibilidade suspensa por decisão judicial" },
  { value: "susp_procedimento", label: "Exigibilidade suspensa por procedimento administrativo" },
];

export const REGIMES_NFSE = [
  { value: "sn", label: "Simples Nacional" },
  { value: "sn_excesso", label: "Simples Nacional - excesso de sublimite de receita bruta" },
  { value: "normal", label: "Regime Normal" },
  { value: "mei", label: "Simples Nacional - Microempreendedor Individual (MEI)" },
];

/** regEspTrib do padrão nacional: os números não são os de outros padrões. */
export const REGIMES_ESPECIAIS = [
  { value: "0", label: "Sem regime" },
  { value: "3", label: "Microempresa Municipal" },
  { value: "2", label: "Estimativa" },
  { value: "6", label: "Sociedade de Profissionais" },
  { value: "1", label: "Cooperativa" },
  { value: "5", label: "Autônomo" },
  { value: "4", label: "Notário e Registrador" },
  { value: "9", label: "Outros" },
];

/** A próxima nota leva o IBS/CBS? A loja em «emitir», ou a homologação com a chave de teste (natureza-56). */
export const enviaIBSCBS = (c?: Schemas["ConfigNFSe"]) => c?.ibscbs_modo === "emitir" || (c?.ambiente === 2 && c.ibscbs_homologacao);

export const APURACOES = [
  { value: "1", label: "Tributos federais e municipal (ISS) pelo Simples Nacional" },
  { value: "2", label: "Tributos federais pelo Simples Nacional e ISS por fora, conforme a legislação municipal" },
  { value: "3", label: "Tributos federais e municipal por fora do Simples Nacional, conforme as legislações federal e municipal" },
];

export const IMUNIDADES = [
  { value: "1", label: "Patrimônio, renda ou serviços uns dos outros (art. 150, VI, a)" },
  { value: "2", label: "Templos de qualquer culto (art. 150, VI, b)" },
  { value: "3", label: "Partidos políticos, fundações, sindicatos e instituições de educação ou assistência social (art. 150, VI, c)" },
  { value: "4", label: "Livros, jornais, periódicos e o papel destinado à sua impressão (art. 150, VI, d)" },
  { value: "5", label: "Fonogramas e videofonogramas musicais brasileiros (art. 150, VI, e)" },
];

export const MOTIVOS_CANCELAMENTO = [
  { value: "1", label: "Erro na emissão" },
  { value: "2", label: "Serviço não prestado" },
  { value: "9", label: "Outros" },
];

/** cMotivo da substituição no padrão nacional (TSCodJustSubst). */
export const MOTIVOS_SUBSTITUICAO = [
  { value: "01", label: "Desenquadramento de NFS-e do Simples Nacional" },
  { value: "02", label: "Enquadramento de NFS-e no Simples Nacional" },
  { value: "03", label: "Inclusão retroativa de imunidade ou isenção" },
  { value: "04", label: "Exclusão retroativa de imunidade ou isenção" },
  { value: "05", label: "Rejeição de NFS-e pelo tomador ou pelo intermediário" },
  { value: "99", label: "Outros" },
];

export const nomeNatureza = (v: string) => NATUREZAS_NFSE.find((n) => n.value === v)?.label ?? v;

/** Abas do que pertence à NFS-e: as notas, as atividades de serviço e as configurações da loja. */
export function NfseTabs() {
  const path = useRouterState({ select: (s) => s.location.pathname });
  const nav = useNavigate();
  const can = useCan();
  const items = [
    { value: "/fiscal/nfse", label: "Notas de serviços", perm: "fiscal.nfse.ver" },
    { value: "/fiscal/nfse/atividades", label: "Atividades de serviço", perm: "fiscal.nfse.ver" },
    { value: "/fiscal/nfse/configuracoes", label: "Configurações da NFS-e", perm: "fiscal.nfse.ver" },
  ].filter((i) => can(i.perm));
  if (items.length === 0) return null;
  const atual = items.find((i) => i.value !== "/fiscal/nfse" && path.startsWith(i.value))?.value ?? "/fiscal/nfse";
  return <Tabs className="reveal" items={items} value={atual} onChange={(v) => nav({ to: v })} />;
}

export const useConfigNFSe = (lojaId?: string, opcoes?: OpcoesAviso) =>
  useQuery({ ...opcoes, enabled: !!lojaId && opcoes?.enabled !== false, queryKey: ["nfse-config", lojaId ?? ""], queryFn: () => api.call(api.client.GET("/fiscal/nfse/config", { params: { query: { loja_id: lojaId } } })), staleTime: 15_000 });

export const useAtividades = (opcoes?: OpcoesAviso) =>
  useQuery({ ...opcoes,
    queryKey: ["nfse-atividades"],
    queryFn: () => api.call(api.client.GET("/fiscal/nfse/atividades", { params: { query: { per_page: 500 } } })).then((r) => r.items),
    staleTime: 30_000,
  });

// Opções da NFS-e que nunca carregaram (TD-ERRO-LISTAS-c): sem isto o campo aparecia vazio ou o «próximo número» errado, sem dizer por quê.
export const ErroAtividades = () => <ErroOpcoes q={useAtividades(SO_AVISA)} oque="as atividades de serviço" />;

/** "2026-11-08T14:30:00Z" → valor de <input type="datetime-local"> no horário de Brasília. */
export { paraInputDataHora };

/**
 * Abre o DANFSe (HTML do Nitrous) numa aba nova, pronto para imprimir.
 * O blob: herda a CSP do app (sem script inline nem on*=), então o botão Imprimir é ligado aqui, pelo opener;
 * só depois o opener é cortado (equivale ao noopener).
 */
export async function abrirDANFSe(id: string) {
  const { blob } = await api.download(`/fiscal/nfse/${id}/danfse`, undefined, "danfse.html", { html: true }); // ROB-92: o DANFSe é HTML de verdade
  const abrir = () =>
    abrirBlobEmAba(new Blob([blob], { type: "text/html;charset=utf-8" }), {
      semNoopener: true,
      aoAbrir: (w) => {
        const ligar = () => {
          w.document.querySelector(".bar button")?.addEventListener("click", () => w.print());
          w.opener = null;
        };
        w.addEventListener("load", ligar, { once: true });
      },
    });
  if (modoToque()) escolherDocumento({ imprimir: abrir, arquivo: new File([blob], "danfse.html", { type: "text/html" }) });
  else abrir();
}
