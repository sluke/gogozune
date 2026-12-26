//go:build darwin && cgo

package usb

/*
#cgo LDFLAGS: -framework IOKit -framework CoreFoundation
#include <IOKit/IOKitLib.h>
#include <IOKit/IOMessage.h>
#include <CoreFoundation/CoreFoundation.h>
#include <stdint.h>

extern void gogozuneUSBEvent(uintptr_t handle, int attached);

static void gz_drain(io_iterator_t iterator, uintptr_t handle, int attached) {
    io_service_t service;
    int found = 0;
    while ((service = IOIteratorNext(iterator)) != 0) {
        IOObjectRelease(service);
        found = 1;
    }
    if (found) {
        gogozuneUSBEvent(handle, attached);
    }
}

static void gz_attach_cb(void *refCon, io_iterator_t iterator) {
    gz_drain(iterator, (uintptr_t)refCon, 1);
}

static void gz_detach_cb(void *refCon, io_iterator_t iterator) {
    gz_drain(iterator, (uintptr_t)refCon, 0);
}

static CFMutableDictionaryRef gz_matching_dict(int vendorID, int productID) {
    CFMutableDictionaryRef dict = IOServiceMatching("IOUSBHostDevice");
    if (!dict) return NULL;
    CFNumberRef vid = CFNumberCreate(kCFAllocatorDefault, kCFNumberIntType, &vendorID);
    CFNumberRef pid = CFNumberCreate(kCFAllocatorDefault, kCFNumberIntType, &productID);
    CFDictionarySetValue(dict, CFSTR("idVendor"), vid);
    CFDictionarySetValue(dict, CFSTR("idProduct"), pid);
    CFRelease(vid);
    CFRelease(pid);
    return dict;
}

typedef struct {
    IONotificationPortRef port;
    CFRunLoopSourceRef source;
    CFRunLoopRef runLoop;
    io_iterator_t attachIter;
    io_iterator_t detachIter;
} gz_usb_ctx;

static gz_usb_ctx *gz_usb_start(int vendorID, int productID, uintptr_t handle) {
    gz_usb_ctx *ctx = (gz_usb_ctx *)calloc(1, sizeof(gz_usb_ctx));
    if (!ctx) return NULL;
    ctx->port = IONotificationPortCreate(kIOMainPortDefault);
    if (!ctx->port) { free(ctx); return NULL; }
    ctx->runLoop = CFRunLoopGetCurrent();
    CFRetain(ctx->runLoop);
    ctx->source = IONotificationPortGetRunLoopSource(ctx->port);
    CFRunLoopAddSource(ctx->runLoop, ctx->source, kCFRunLoopDefaultMode);

    CFMutableDictionaryRef d1 = gz_matching_dict(vendorID, productID);
    CFMutableDictionaryRef d2 = gz_matching_dict(vendorID, productID);
    IOServiceAddMatchingNotification(ctx->port, kIOFirstMatchNotification, d1, gz_attach_cb, (void *)handle, &ctx->attachIter);
    IOServiceAddMatchingNotification(ctx->port, kIOTerminatedNotification, d2, gz_detach_cb, (void *)handle, &ctx->detachIter);

    // Arm notifications and immediately report an already-attached device.
    gz_drain(ctx->attachIter, handle, 1);
    gz_drain(ctx->detachIter, handle, 0);
    return ctx;
}

static void gz_usb_stop(gz_usb_ctx *ctx) {
    if (!ctx) return;
    if (ctx->runLoop) {
        CFRunLoopStop(ctx->runLoop);
    }
}

static void gz_usb_free(gz_usb_ctx *ctx) {
    if (!ctx) return;
    if (ctx->attachIter) IOObjectRelease(ctx->attachIter);
    if (ctx->detachIter) IOObjectRelease(ctx->detachIter);
    if (ctx->runLoop && ctx->source) {
        CFRunLoopRemoveSource(ctx->runLoop, ctx->source, kCFRunLoopDefaultMode);
    }
    if (ctx->port) IONotificationPortDestroy(ctx->port);
    if (ctx->runLoop) CFRelease(ctx->runLoop);
    free(ctx);
}
*/
import "C"

import (
	"runtime"
	"runtime/cgo"
	"sync"

	"gogozune/internal/model"
)

// Watcher listens for Zune USB attach/detach events on macOS via IOKit.
type Watcher struct {
	mu       sync.Mutex
	ctx      *C.gz_usb_ctx
	handle   cgo.Handle
	stopped  bool
	done     chan struct{}
	onAttach func()
	onDetach func()
}

//export gogozuneUSBEvent
func gogozuneUSBEvent(handle C.uintptr_t, attached C.int) {
	h := cgo.Handle(uintptr(handle))
	w, ok := h.Value().(*Watcher)
	if !ok || w == nil {
		return
	}
	if attached != 0 {
		if w.onAttach != nil {
			go w.onAttach()
		}
	} else {
		if w.onDetach != nil {
			go w.onDetach()
		}
	}
}

// Start begins watching for Microsoft Zune (045E:0710) attach/detach events.
// If a Zune is already plugged in, onAttach is invoked immediately.
func Start(onAttach, onDetach func()) *Watcher {
	w := &Watcher{
		done:     make(chan struct{}),
		onAttach: onAttach,
		onDetach: onDetach,
	}
	w.handle = cgo.NewHandle(w)

	ready := make(chan struct{})
	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		defer close(w.done)

		ctx := C.gz_usb_start(C.int(model.ZuneVendorID), C.int(model.ZuneProductID), C.uintptr_t(w.handle))
		w.mu.Lock()
		w.ctx = ctx
		alreadyStopped := w.stopped
		w.mu.Unlock()
		close(ready)

		if ctx != nil && !alreadyStopped {
			C.CFRunLoopRun()
		}
		if ctx != nil {
			C.gz_usb_free(ctx)
		}
		w.handle.Delete()
	}()
	<-ready
	return w
}

// Stop terminates the IOKit runloop and releases resources.
func (w *Watcher) Stop() {
	if w == nil {
		return
	}
	w.mu.Lock()
	if w.stopped {
		w.mu.Unlock()
		return
	}
	w.stopped = true
	ctx := w.ctx
	w.mu.Unlock()

	if ctx != nil {
		C.gz_usb_stop(ctx)
	}
	<-w.done
}
