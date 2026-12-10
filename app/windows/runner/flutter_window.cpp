#include "flutter_window.h"

#include <flutter/standard_method_codec.h>

#include <shobjidl.h>
#include <wrl/client.h>

#include <optional>
#include <string>
#include <utility>

#include "flutter/generated_plugin_registrant.h"

namespace {

// Native folder picker for the scrape settings page. Returns a UTF-8 path, or
// nullopt when the user cancels or COM could not create the dialog.
std::optional<std::string> PickFolder(HWND owner) {
  const HRESULT initialized = CoInitializeEx(nullptr, COINIT_APARTMENTTHREADED);
  // Only balance our own initialisation. S_FALSE means COM was already set up
  // (the Flutter engine does this too) and must not be torn down here.
  const bool uninitialize = initialized == S_OK;

  std::optional<std::string> result;
  Microsoft::WRL::ComPtr<IFileOpenDialog> dialog;
  if (SUCCEEDED(CoCreateInstance(CLSID_FileOpenDialog, nullptr,
                                 CLSCTX_INPROC_SERVER,
                                 IID_PPV_ARGS(&dialog)))) {
    DWORD options = 0;
    if (SUCCEEDED(dialog->GetOptions(&options))) {
      dialog->SetOptions(options | FOS_PICKFOLDERS | FOS_FORCEFILESYSTEM);
    }
    if (SUCCEEDED(dialog->Show(owner))) {
      Microsoft::WRL::ComPtr<IShellItem> item;
      PWSTR wide_path = nullptr;
      if (SUCCEEDED(dialog->GetResult(&item)) &&
          SUCCEEDED(item->GetDisplayName(SIGDN_FILESYSPATH, &wide_path)) &&
          wide_path != nullptr) {
        const int size = WideCharToMultiByte(CP_UTF8, 0, wide_path, -1, nullptr,
                                             0, nullptr, nullptr);
        if (size > 1) {
          std::string path(static_cast<size_t>(size), '\0');
          WideCharToMultiByte(CP_UTF8, 0, wide_path, -1, path.data(), size,
                              nullptr, nullptr);
          path.pop_back();
          result = std::move(path);
        }
        CoTaskMemFree(wide_path);
      }
    }
  }

  if (uninitialize) {
    CoUninitialize();
  }
  return result;
}

}  // namespace

FlutterWindow::FlutterWindow(const flutter::DartProject& project)
    : project_(project) {}

FlutterWindow::~FlutterWindow() {}

bool FlutterWindow::OnCreate() {
  if (!Win32Window::OnCreate()) {
    return false;
  }

  RECT frame = GetClientArea();

  // The size here must match the window dimensions to avoid unnecessary surface
  // creation / destruction in the startup path.
  flutter_controller_ = std::make_unique<flutter::FlutterViewController>(
      frame.right - frame.left, frame.bottom - frame.top, project_);
  // Ensure that basic setup of the controller was successful.
  if (!flutter_controller_->engine() || !flutter_controller_->view()) {
    return false;
  }
  RegisterPlugins(flutter_controller_->engine());
  HWND view_hwnd = flutter_controller_->view()->GetNativeWindow();
  SetChildContent(view_hwnd);

  window_channel_ =
      std::make_unique<flutter::MethodChannel<flutter::EncodableValue>>(
          flutter_controller_->engine()->messenger(), "meowflix/window",
          &flutter::StandardMethodCodec::GetInstance());
  // The view covers the client area, so it, not the top-level window, is the
  // window Windows hit-tests for the custom caption buttons.
  SetMaximizeButtonHoverCallback([this](bool hovered) {
    if (window_channel_) {
      window_channel_->InvokeMethod(
          "maximizeHover",
          std::make_unique<flutter::EncodableValue>(hovered));
    }
  });
  AttachMaximizeButtonHitTest(view_hwnd);

  window_channel_->SetMethodCallHandler(
      [this](const flutter::MethodCall<flutter::EncodableValue>& call,
             std::unique_ptr<flutter::MethodResult<flutter::EncodableValue>>
                 result) {
        if (call.method_name() == "pickFolder") {
          const std::optional<std::string> path = PickFolder(GetHandle());
          result->Success(path ? flutter::EncodableValue(*path)
                               : flutter::EncodableValue());
          return;
        }
        result->NotImplemented();
      });

  flutter_controller_->engine()->SetNextFrameCallback([&]() {
    this->Show();
  });

  // Flutter can complete the first frame before the "show window" callback is
  // registered. The following call ensures a frame is pending to ensure the
  // window is shown. It is a no-op if the first frame hasn't completed yet.
  flutter_controller_->ForceRedraw();

  return true;
}

void FlutterWindow::OnDestroy() {
  SetMaximizeButtonHoverCallback(nullptr);
  if (flutter_controller_) {
    flutter_controller_ = nullptr;
  }

  Win32Window::OnDestroy();
}

LRESULT
FlutterWindow::MessageHandler(HWND hwnd, UINT const message,
                              WPARAM const wparam,
                              LPARAM const lparam) noexcept {
  // Give Flutter, including plugins, an opportunity to handle window messages.
  if (flutter_controller_) {
    std::optional<LRESULT> result =
        flutter_controller_->HandleTopLevelWindowProc(hwnd, message, wparam,
                                                      lparam);
    if (result) {
      return *result;
    }
  }

  switch (message) {
    case WM_FONTCHANGE:
      flutter_controller_->engine()->ReloadSystemFonts();
      break;
  }

  return Win32Window::MessageHandler(hwnd, message, wparam, lparam);
}
