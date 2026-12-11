import { Modal } from './Modal';
import { AlertCircle, CheckCircle2, Info } from 'lucide-react';

interface AlertModalProps {
  message: string;
  onClose: () => void;
}

export function AlertModal({ message, onClose }: AlertModalProps) {
  let type: 'success' | 'danger' | 'info' = 'info';
  const lowercaseMsg = message.toLowerCase();

  if (
    lowercaseMsg.includes('错误') ||
    lowercaseMsg.includes('失败') ||
    lowercaseMsg.includes('error') ||
    lowercaseMsg.includes('failed') ||
    lowercaseMsg.includes('invalid') ||
    lowercaseMsg.includes('请求体格式错误') ||
    lowercaseMsg.includes('未找到')
  ) {
    type = 'danger';
  } else if (
    lowercaseMsg.includes('成功') ||
    lowercaseMsg.includes('完成') ||
    lowercaseMsg.includes('success') ||
    lowercaseMsg.includes('complete') ||
    lowercaseMsg.includes('正常')
  ) {
    type = 'success';
  }

  const icon = type === 'danger' ? <AlertCircle size={20} className="text-danger" /> : type === 'success' ? <CheckCircle2 size={20} className="text-success" /> : <Info size={20} className="text-info" />;
  const iconContainerClass = type === 'danger' ? 'bg-dangerSoft' : type === 'success' ? 'bg-successSoft' : 'bg-infoSoft';

  return (
    <Modal title="提示" onClose={onClose} maxWidth={380}>
      <div className="flex flex-col items-center gap-3 p-5 text-center">
        <div className={`flex h-9 w-9 items-center justify-center rounded-full ${iconContainerClass}`}>{icon}</div>
        <p className="m-0 max-w-full whitespace-pre-wrap text-[12px] font-medium leading-relaxed text-textPrimary">{message}</p>
      </div>
      <div className="modal-footer !justify-center">
        <button type="button" onClick={onClose} className="btn btn-primary w-full">确定</button>
      </div>
    </Modal>
  );
}
