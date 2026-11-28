### Changed

- On Linux, jamb loads only the Vulkan driver of the compositor's GPU, with `VK_LUNARG_direct_driver_loading`, instead
  of every installed driver. Mesa's software driver (lavapipe) and the LLVM library it links are no longer loaded, which
  takes about 30 MB off a hello-world app's resident memory on a desktop with an NVIDIA GPU, and moves the window to
  the GPU sooner. jamb falls back to every driver when a loader variable such as `VK_DRIVER_FILES` is set, or when the
  compositor's driver cannot be found or has no GPU that qualifies.
