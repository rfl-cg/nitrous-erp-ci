// A baixa já foi gravada e o envio do comprovante falhou: o aviso das duas janelas (folha do celular e janela do computador).
export function ComprovanteNaoAnexado({ nome, falha }: { nome: string; falha: string }) {
  return (
    <>
      <div className="note warn" role="alert" style={{ overflowWrap: "anywhere" }} data-testid="baixa-comprovante-falhou">
        A baixa foi registrada, mas o comprovante «{nome}» não foi anexado: {falha}
      </div>
      <p style={{ margin: "12px 0 0", color: "var(--text-2)", overflowWrap: "anywhere" }}>Anexe o comprovante novamente agora ou depois, na seção «Anexos» da conta.</p>
    </>
  );
}
