export interface ClientOcrDevice {
  id: string;
  engine: 'deepdoc' | 'paddleocr-vl';
  name: string;
  ready: boolean;
  online: boolean;
  last_seen: string;
}
