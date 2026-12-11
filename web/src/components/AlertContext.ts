import { createContext, useContext } from 'react';

interface AlertContextType {
  showAlert: (message: string) => void;
}

export const AlertContext = createContext<AlertContextType | undefined>(undefined);

export function useAlert() {
  const context = useContext(AlertContext);
  if (!context) {
    throw new Error('useAlert must be used within an AlertProvider');
  }
  return context;
}
