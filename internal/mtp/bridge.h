#ifndef GOGOZUNE_MTP_BRIDGE_H
#define GOGOZUNE_MTP_BRIDGE_H

#include <stdint.h>
#include <libmtp.h>

extern int gogozuneProgressCB(uint64_t sent, uint64_t total, void *data);

static inline int gz_progress_trampoline(uint64_t const sent, uint64_t const total, void const * const data) {
    return gogozuneProgressCB((uint64_t)sent, (uint64_t)total, (void *)data);
}

static inline LIBMTP_mtpdevice_t *gz_open_raw_device(LIBMTP_raw_device_t *raw, uintptr_t handle) {
    return LIBMTP_Open_Raw_Device_With_Progress(raw, gz_progress_trampoline, (void const *)handle);
}

static inline LIBMTP_track_t *gz_get_tracklisting(LIBMTP_mtpdevice_t *dev, uintptr_t handle) {
    return LIBMTP_Get_Tracklisting_With_Callback(dev, gz_progress_trampoline, (void const *)handle);
}

static inline int gz_get_track_to_file(LIBMTP_mtpdevice_t *dev, uint32_t id, const char *path, uintptr_t handle) {
    return LIBMTP_Get_Track_To_File(dev, id, path, gz_progress_trampoline, (void const *)handle);
}

static inline int gz_send_track_from_file(LIBMTP_mtpdevice_t *dev, const char *path, LIBMTP_track_t *track, uintptr_t handle) {
    return LIBMTP_Send_Track_From_File(dev, path, track, gz_progress_trampoline, (void const *)handle);
}

static inline LIBMTP_file_t *gz_get_filelisting(LIBMTP_mtpdevice_t *dev, uintptr_t handle) {
    return LIBMTP_Get_Filelisting_With_Callback(dev, gz_progress_trampoline, (void const *)handle);
}

static inline int gz_get_file_to_file(LIBMTP_mtpdevice_t *dev, uint32_t id, const char *path, uintptr_t handle) {
    return LIBMTP_Get_File_To_File(dev, id, path, gz_progress_trampoline, (void const *)handle);
}

static inline int gz_send_file_from_file(LIBMTP_mtpdevice_t *dev, const char *path, LIBMTP_file_t *filedata, uintptr_t handle) {
    return LIBMTP_Send_File_From_File(dev, path, filedata, gz_progress_trampoline, (void const *)handle);
}

static inline uint32_t gz_album_track_at(LIBMTP_album_t *album, uint32_t i) {
    return album->tracks[i];
}

static inline uint32_t gz_playlist_track_at(LIBMTP_playlist_t *pl, uint32_t i) {
    return pl->tracks[i];
}

static inline void gz_set_album_tracks(LIBMTP_album_t *album, uint32_t *tracks, uint32_t count) {
    album->tracks = tracks;
    album->no_tracks = count;
}

static inline void gz_set_playlist_tracks(LIBMTP_playlist_t *pl, uint32_t *tracks, uint32_t count) {
    pl->tracks = tracks;
    pl->no_tracks = count;
}

#endif
