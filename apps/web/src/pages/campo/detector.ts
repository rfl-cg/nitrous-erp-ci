// Quem lê o código na imagem da câmera: o `BarcodeDetector` do navegador (Chrome/Android, Edge, Safari recente) quando ele existe
// e entende EAN-13; senão o leitor em WebAssembly (`detector-wasm.ts`), que só baixa quando alguém abre o leitor sem suporte nativo.

export type Leitura = { rawValue: string };
export type Detector = { detect: (fonte: HTMLVideoElement) => Promise<Leitura[]> };

/** Formatos de produto e de etiqueta que o vendedor encontra: EAN/UPC (unidade), ITF-14 (caixa), Code 128/39 (código da casa) e QR. */
export const FORMATOS = ["ean_13", "ean_8", "upc_a", "upc_e", "itf", "code_128", "code_39", "qr_code"];

type NativoCtor = (new (o: { formats: string[] }) => Detector) & { getSupportedFormats?: () => Promise<string[]> };

export async function criarDetector(): Promise<Detector> {
  const Nativo = (globalThis as { BarcodeDetector?: NativoCtor }).BarcodeDetector;
  if (Nativo) {
    try {
      const aceitos = (await Nativo.getSupportedFormats?.()) ?? FORMATOS;
      // alguns navegadores anunciam o detector mas não leem EAN: aí vale mais o leitor próprio
      if (aceitos.includes("ean_13")) return new Nativo({ formats: FORMATOS.filter((f) => aceitos.includes(f)) });
    } catch {
      // melhor-esforço: cai no leitor próprio
    }
  }
  const { criarDetectorWasm } = await import("./detector-wasm");
  return criarDetectorWasm(FORMATOS);
}
