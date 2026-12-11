import { useCallback, useState, useEffect } from 'react';
import type { ReactNode } from 'react';
import { AlertModal } from './AlertModal';
import { AlertContext } from './AlertContext';

export function AlertProvider({ children }: { children: ReactNode }) {
  const [alertQueue, setAlertQueue] = useState<string[]>([]);

  const showAlert = useCallback((message: string) => {
    setAlertQueue((prev) => [...prev, message]);
  }, []);

  useEffect(() => {
    const originalAlert = window.alert;
    window.alert = (message: any) => {
      showAlert(String(message));
    };
    return () => {
      window.alert = originalAlert;
    };
  }, [showAlert]);

  const handleClose = () => {
    setAlertQueue((prev) => prev.slice(1));
  };

  return (
    <AlertContext.Provider value={{ showAlert }}>
      {children}
      {alertQueue.length > 0 && (
        <AlertModal message={alertQueue[0]} onClose={handleClose} />
      )}
    </AlertContext.Provider>
  );
}
