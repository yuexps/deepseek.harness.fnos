import { defineStore } from 'pinia'
import { ref, computed } from 'vue'
import { configApi } from '../api'
import type { SettingsConfig, RequestResult } from '../types/api'

export const useConfigStore = defineStore('config', () => {
  const config = ref<SettingsConfig>({
    server_port: 2298,
    proxy_port: 2299,
    heap_memory_limit: 0,
    network_proxy: '',
    proxy_dsh_runtime: false,
    npm_registry: 'https://registry.npmmirror.com',
    update_channel: 'latest',
    access_mode: 'fngateway',
    reverse_proxy_url: '',
    access_password: ''
  })

  const savedConfig = ref<SettingsConfig | null>(null)
  const loading = ref(false)
  const saving = ref(false)
  const loadError = ref(false)
  const lastErrorMessage = ref('')
  const configLoaded = ref(false)

  // 检测是否存在未保存的配置更改
  const isChanged = computed(() => {
    if (!savedConfig.value) return false
    return (
      config.value.server_port !== savedConfig.value.server_port ||
      config.value.proxy_port !== savedConfig.value.proxy_port ||
      (config.value.heap_memory_limit ?? 0) !== (savedConfig.value.heap_memory_limit ?? 0) ||
      (config.value.access_mode || 'fngateway') !== (savedConfig.value.access_mode || 'fngateway') ||
      (config.value.network_proxy || '') !== (savedConfig.value.network_proxy || '') ||
      Boolean(config.value.proxy_dsh_runtime) !== Boolean(savedConfig.value.proxy_dsh_runtime) ||
      (config.value.npm_registry || 'https://registry.npmmirror.com') !== (savedConfig.value.npm_registry || 'https://registry.npmmirror.com') ||
      (config.value.update_channel || 'latest') !== (savedConfig.value.update_channel || 'latest') ||
      (config.value.reverse_proxy_url || '') !== (savedConfig.value.reverse_proxy_url || '') ||
      (config.value.access_password || '') !== (savedConfig.value.access_password || '')
    )
  })

  // 内部监听端口是否变更
  const isServerPortChanged = computed(() => {
    if (!savedConfig.value) return false
    return config.value.server_port !== savedConfig.value.server_port
  })

  // 反向代理端口是否变更
  const isProxyPortChanged = computed(() => {
    if (!savedConfig.value) return false
    return config.value.proxy_port !== savedConfig.value.proxy_port
  })

  // 堆内存上限是否变更
  const isHeapMemoryChanged = computed(() => {
    if (!savedConfig.value) return false
    return (config.value.heap_memory_limit ?? 0) !== (savedConfig.value.heap_memory_limit ?? 0)
  })

  // DSH 运行时代理配置是否变更（影响后端运行时环境变量）
  const isProxyDshChanged = computed(() => {
    if (!savedConfig.value) return false
    const oldEffective = Boolean(savedConfig.value.network_proxy) && Boolean(savedConfig.value.proxy_dsh_runtime)
    const newEffective = Boolean(config.value.network_proxy) && Boolean(config.value.proxy_dsh_runtime)
    return oldEffective !== newEffective || (newEffective && config.value.network_proxy !== savedConfig.value.network_proxy)
  })

  // 放弃修改，还原为当前已保存的服务器配置
  function resetConfig() {
    if (savedConfig.value) {
      config.value = { ...savedConfig.value }
    }
  }

  // 规范化服务端配置，补齐后端 omitempty 省略的默认值字段
  function normalizeConfig(raw: SettingsConfig): SettingsConfig {
    const data: SettingsConfig = { ...raw }
    if (!data.access_mode) {
      data.access_mode = data.reverse_proxy_url ? 'custom' : 'fngateway'
    }
    data.heap_memory_limit = data.heap_memory_limit ?? 0
    data.proxy_dsh_runtime = Boolean(data.proxy_dsh_runtime)
    data.network_proxy = data.network_proxy ?? ''
    data.reverse_proxy_url = data.reverse_proxy_url ?? ''
    data.access_password = data.access_password ?? ''
    if (!data.npm_registry) {
      data.npm_registry = 'https://registry.npmmirror.com'
    }
    const storedChannel = String(data.update_channel || '')
    if (storedChannel === 'stable') {
      data.update_channel = 'latest'
    } else if (!['latest', 'alpha', 'next', 'newest'].includes(storedChannel)) {
      data.update_channel = 'latest'
    }
    return data
  }

  // 加载服务端配置
  async function fetchConfig(force = false): Promise<void> {
    if (configLoaded.value && !force) return
    loading.value = true
    loadError.value = false
    lastErrorMessage.value = ''
    try {
      const res = await configApi.getConfig()
      if (res.success && res.data) {
        const data = normalizeConfig(res.data)
        config.value = { ...data }
        savedConfig.value = { ...data }
        configLoaded.value = true
      } else {
        loadError.value = true
        lastErrorMessage.value = res.message || '加载配置失败'
      }
    } catch (e: any) {
      loadError.value = true
      lastErrorMessage.value = e?.message || '加载配置失败'
    } finally {
      loading.value = false
    }
  }

  // 手动保存配置
  async function saveConfig(): Promise<RequestResult<SettingsConfig>> {
    if (saving.value) {
      return { success: false, message: '正在保存中，请稍候' }
    }
    saving.value = true
    try {
      if (!config.value.network_proxy?.trim()) {
        config.value.proxy_dsh_runtime = false
      }
      const res = await configApi.saveConfig(config.value)
      if (res.success && res.data) {
        const data = normalizeConfig(res.data)
        config.value = { ...data }
        savedConfig.value = { ...data }
      }
      return res
    } finally {
      saving.value = false
    }
  }

  return {
    config,
    savedConfig,
    loading,
    saving,
    loadError,
    lastErrorMessage,
    configLoaded,
    isChanged,
    isServerPortChanged,
    isProxyPortChanged,
    isHeapMemoryChanged,
    isProxyDshChanged,
    fetchConfig,
    saveConfig,
    resetConfig
  }
}, {
  persist: {
    paths: ['config', 'savedConfig', 'configLoaded']
  }
})
