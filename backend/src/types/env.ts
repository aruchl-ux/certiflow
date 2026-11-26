export type AppEnv = {
  Bindings: {
    SUPABASE_URL: string;
    SUPABASE_SERVICE_ROLE_KEY: string;
    JWT_SECRET: string;
    FRONTEND_URL: string;
    NODE_ENV: string;
    // Optional capacity tunables (see middleware/admission.ts, services/jobQueue.ts)
    ADMISSION_MAX_ACTIVE?: string;
    ADMISSION_MAX_WAITING?: string;
    ADMISSION_WAIT_MS?: string;
    DOC_CONCURRENCY?: string;
  };
  Variables: {
    user: {
      userId: string;
      employeeId: string | null;
      role: string;
    };
  };
};
