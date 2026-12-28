import type { Schemas } from "@nitrous/api-client";

const status = {
  valida: { rotulo: "Assinatura válida", cor: "verde" },
  invalida: { rotulo: "Assinatura inválida", cor: "vermelho" },
  sem_assinatura: { rotulo: "Sem assinatura", cor: "cinza" },
  cadeia_nao_confiavel: { rotulo: "Cadeia não confiável", cor: "amarelo" },
  identidade_nao_verificada: { rotulo: "Identidade não verificada", cor: "amarelo" },
};

/** nfse: a assinatura da NFS-e é a da Sefin (cadeia ICP-Brasil), não a do prestador; «válida» não confirma quem prestou o serviço. */
export function SeloAssinaturaXML({ verificacao, motivo = false, nfse = false }: { verificacao?: Schemas["VerificacaoXML"] | null; motivo?: boolean; nfse?: boolean }) {
  if (!verificacao) return null;
  const s = nfse && verificacao.status === "valida" ? { ...status.valida, rotulo: "Assinatura da Sefin válida" } : status[verificacao.status];
  return (
    <div>
      <span className={`status sit-${s.cor}`} title={verificacao.motivo}>{s.rotulo}</span>
      {motivo && <small className="muted" style={{ display: "block", whiteSpace: "normal" }}>{verificacao.motivo}</small>}
    </div>
  );
}
